package media

import (
	"errors"
	"io"
	"math/bits"
	"os"
	"sort"
)

// Matroska timestamps are often rounded to milliseconds. Count frames from
// the codec packet headers to avoid accumulating that rounding error on seeks.
type MatroskaAudio struct {
	f      *os.File
	Header []byte
	Codec  string
	Total  int64
	frames []mkPacket
	next   int
	buf    []byte
}
type mkPacket struct {
	frame, offset int64
	size          int
}

func OpenMatroskaAudio(f *os.File) (*MatroskaAudio, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	r := Record{Tags: Tags{}}
	r.Size = fi.Size()
	m, err := inspectMK(f, &r, false)
	if err != nil {
		return nil, err
	}
	switch r.Codec {
	case "OPUS", "FLAC", "AAC":
	default:
		return nil, errors.New("Matroska 试听支持 Opus、FLAC 和 AAC-LC")
	}
	a := &MatroskaAudio{f: f, Codec: r.Codec, Header: m.private}
	w := borrowWindow(f)
	defer w.release()
	var padding int64
	err = ebWalk(w, m.segment, func(c ebRange) error {
		if c.id != mkCluster {
			return nil
		}
		return ebWalk(w, c, func(b ebRange) error {
			var block ebRange
			var trim int64
			switch b.id {
			case 0xa3:
				block = b
			case 0xa0:
				err := ebWalk(w, b, func(item ebRange) error {
					switch item.id {
					case 0xa1:
						block = item
					case 0x75a2:
						if item.end-item.body > 8 {
							return errLayout
						}
						v, e := readAt(w, item.body, item.end-item.body)
						if e != nil || len(v) == 0 || v[0]&128 != 0 || ebNum(v) > 1e9 {
							return errLayout
						}
						trim = (int64(ebNum(v))*int64(r.Rate) + 500000000) / 1000000000
					}
					return nil
				})
				if err != nil {
					return err
				}
			default:
				return nil
			}
			if block.id == 0 || padding != 0 {
				return errLayout
			}
			padding = trim
			return a.indexBlock(w, block, m.track)
		})
	})
	if err != nil {
		return nil, err
	}
	if a.Total <= padding || len(a.frames) == 0 {
		return nil, errLayout
	}
	a.Total -= padding
	return a, nil
}

func (a *MatroskaAudio) indexBlock(w io.ReaderAt, b ebRange, track uint64) error {
	var h [16]byte
	buf := h[:min(16, b.end-b.body)]
	if _, err := w.ReadAt(buf, b.body); err != nil {
		return err
	}
	id, n := ebVint(buf, false)
	if id != track || n+3 >= len(buf) {
		return errLayout
	}
	mode := (h[n+2] >> 1) & 3
	pos := b.body + int64(n) + 3
	var sizes [256]int64
	count := 1
	if mode != 0 {
		count = int(h[n+3]) + 1
		if count < 2 {
			return errLayout
		}
		pos++
	}
	var used int64
	for i := 0; i < count-1; i++ {
		switch mode {
		case 1: // Xiph lacing.
			for {
				if pos >= b.end || sizes[i] >= 16<<20 {
					return errLayout
				}
				if _, err := w.ReadAt(h[:1], pos); err != nil {
					return err
				}
				pos++
				sizes[i] += int64(h[0])
				if h[0] != 255 {
					break
				}
			}
		case 2:
			if (b.end-pos)%int64(count) != 0 {
				return errLayout
			}
			sizes[i] = (b.end - pos) / int64(count)
		case 3: // EBML lacing. Sizes after the first are biased signed deltas.
			if pos >= b.end {
				return errLayout
			}
			v := h[:min(8, b.end-pos)]
			if _, err := w.ReadAt(v, pos); err != nil {
				return err
			}
			num, width := ebVint(v, false)
			if width == 0 {
				return errLayout
			}
			pos += int64(width)
			sizes[i] = int64(num)
			if i != 0 {
				sizes[i] += sizes[i-1] - (1<<(7*width-1) - 1)
			}
		}
		if sizes[i] < 1 || sizes[i] > 16<<20 {
			return errLayout
		}
		used += sizes[i]
	}
	sizes[count-1] = b.end - pos - used
	for _, size := range sizes[:count] {
		if size < 1 || size > 16<<20 || pos+size > b.end || len(a.frames) >= 2<<20 {
			return errLayout
		}
		prefix := h[:min(16, size)]
		if _, err := w.ReadAt(prefix, pos); err != nil {
			return err
		}
		n := packetSamples(a.Codec, prefix)
		if n <= 0 {
			return errLayout
		}
		a.frames = append(a.frames, mkPacket{a.Total, pos, int(size)})
		a.Total += n
		pos += size
	}
	return nil
}

func packetSamples(codec string, h []byte) int64 {
	switch codec {
	case "OPUS":
		if len(h) == 0 {
			return 0
		}
		config := h[0] >> 3
		var n int64
		switch {
		case config >= 16:
			n = 120 << (config & 3)
		case config >= 12:
			n = 480 << (config & 1)
		default:
			n = []int64{480, 960, 1920, 2880}[config&3]
		}
		switch h[0] & 3 {
		case 1, 2:
			n *= 2
		case 3:
			if len(h) < 2 {
				return 0
			}
			n *= int64(h[1] & 63)
		}
		if n > 5760 {
			return 0
		}
		return n
	case "AAC":
		return 1024
	case "FLAC":
		if len(h) < 6 || h[0] != 255 || h[1]&0xfe != 0xf8 {
			return 0
		}
		code := h[2] >> 4
		switch code {
		case 0:
			return 0
		case 1:
			return 192
		case 2, 3, 4, 5:
			return 576 << (code - 2)
		case 6, 7:
			// UTF-8 coded frame/sample number precedes the explicit size.
			at := 4 + max(1, bits.LeadingZeros8(^h[4]))
			if at >= len(h) {
				return 0
			}
			if code == 6 {
				return int64(h[at]) + 1
			}
			if at+2 > len(h) {
				return 0
			}
			return int64(be.Uint16(h[at:])) + 1
		default:
			return 256 << (code - 8)
		}
	}
	return 0
}
func (a *MatroskaAudio) SeekFrame(frame int64) (int64, error) {
	if frame < 0 || frame > a.Total {
		return 0, io.EOF
	}
	a.next = sort.Search(len(a.frames), func(i int) bool { return a.frames[i].frame > frame }) - 1
	return a.frames[a.next].frame, nil
}
func (a *MatroskaAudio) ReadPacket() ([]byte, error) {
	if a.next >= len(a.frames) {
		return nil, io.EOF
	}
	p := a.frames[a.next]
	if cap(a.buf) < p.size {
		a.buf = make([]byte, p.size)
	}
	a.next++
	_, err := a.f.ReadAt(a.buf[:p.size], p.offset)
	return a.buf[:p.size], err
}
func (a *MatroskaAudio) Close() error { return a.f.Close() }
