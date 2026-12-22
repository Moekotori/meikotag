package media

import (
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// A short read window amortizes frame-header reads. Skipping a large APIC
// or FLAC picture uses an offset, never a read of the payload.
type window struct {
	f      io.ReaderAt
	b      []byte
	offset int64
}

func (w *window) ReadAt(dst []byte, off int64) (int, error) {
	if len(dst) > 8192 {
		return w.f.ReadAt(dst, off)
	}
	if off < w.offset || off+int64(len(dst)) > w.offset+int64(len(w.b)) {
		if w.b == nil {
			w.b = make([]byte, 8192)
		}
		n, err := w.f.ReadAt(w.b[:cap(w.b)], off)
		w.offset = off
		w.b = w.b[:n]
		if n < len(dst) {
			return 0, err
		}
	}
	return copy(dst, w.b[off-w.offset:]), nil
}

func scanID3(f io.ReaderAt, off, n int64, r *Record, artOnly bool) error {
	var pic pictureFrame
	w := &window{f: f}
	h, e := readAt(w, off, 10)
	if e != nil || string(h[:3]) != "ID3" || h[3] < 3 || h[3] > 4 || h[5] != 0 {
		return errLayout
	}
	size := syncSize(h[6:])
	if size < 0 || size+10 > n {
		return errLayout
	}
	pos := off + 10
	limit := pos + size
	for i := 0; pos+10 <= limit; i++ {
		if i > 8192 {
			return errLayout
		}
		hdr, e := readAt(w, pos, 10)
		if e != nil {
			return e
		}
		if hdr[0] == 0 {
			break
		}
		name := string(hdr[:4])
		l := int64(be.Uint32(hdr[4:]))
		if h[3] == 4 {
			l = syncSize(hdr[4:])
		}
		pos += 10
		if l < 0 || l > limit-pos {
			return errLayout
		}
		if artOnly {
			if name == "APIC" {
				if hdr[9] != 0 {
					return errLayout
				}
				if err := pic.apic(w, pos, l); err != nil {
					return err
				}
				if pic.front {
					break
				}
			}
			pos += l
			continue
		}
		switch name {
		case "APIC":
			r.HasCover = true
		case "SYLT":
			r.HasLyrics = true
		case "USLT":
			if l >= 4 && hdr[9] == 0 {
				b, err := readAt(w, pos, min(l, 8192))
				if err != nil {
					return err
				}
				desc, rest := splitText(b[0], b[4:])
				if (len(rest) > 0 || l > int64(len(b))) && IsOriginal("LYRICS:"+desc) {
					r.HasLyrics = true
				}
			}
		case "TIT2", "TPE1", "TALB", "TXXX":
			if l > 1 && hdr[9] == 0 {
				b, err := readAt(w, pos, min(l, 8192))
				if err != nil {
					return err
				}
				if name == "TXXX" {
					key, _ := splitText(b[0], b[1:])
					if IsOriginal(key) {
						r.HasLyrics = true
					}
				} else {
					key := id3Keys[name]
					r.Tags[key] = append(r.Tags[key], strings.Split(decodeText(b[0], b[1:]), "\x00")...)
				}
			}
		}
		pos += l
	}
	return pic.readAPIC(w, r)
}
func quickMP3(r *Record) error {
	f, err := os.Open(r.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	r.identify(f)
	start, end := int64(0), r.Size
	header, e := readAt(f, 0, 10)
	if e != nil {
		return e
	}
	if string(header[:3]) == "ID3" {
		if err = scanID3(f, 0, r.Size, r, false); err != nil {
			return err
		}
		start = 10 + syncSize(header[6:])
	}
	if end >= 128 {
		tail, e := readAt(f, end-128, 128)
		if e != nil {
			return e
		}
		if string(tail[:3]) == "TAG" {
			end -= 128
			for i, k := range []string{"TITLE", "ARTIST", "ALBUM"} {
				if r.Tags.First(k) == "" {
					v := strings.TrimSpace(legacy(tail[i*30+3 : i*30+33]))
					if v != "" {
						r.Tags[k] = []string{v}
					}
				}
			}
		}
	}
	b, e := readAt(f, start, min(4096, end-start))
	if e != nil {
		return e
	}
	for len(b) > 4 {
		h := be.Uint32(b)
		ver, layer, br, sr := (h>>19)&3, (h>>17)&3, (h>>12)&15, (h>>10)&3
		if r.Format != "MP3" && (layer == 3 || layer == 2) && h&0xffe00000 == 0xffe00000 && ver != 1 && br > 0 && br < 15 && sr < 3 {
			// MPEG Layer I uses four-byte slots and 384 samples per frame.
			// Layer II uses one-byte slots and 1152 samples per frame.
			rate := []int{44100, 48000, 32000}[sr]
			speed := int(br) * 32
			if layer == 2 {
				speed = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384}[br]
			}
			if ver != 3 {
				rate /= 2
				if ver == 0 {
					rate /= 2
				}
				speed = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}[br]
				if layer == 2 {
					speed = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
				}
			}
			next := 4 * (12000*speed/rate + int(h>>9&1))
			if layer == 2 {
				next = 144000*speed/rate + int(h>>9&1)
			}
			if next+4 > len(b) || (be.Uint32(b[next:])^h)&0xfffe0c00 != 0 {
				return errLayout
			}
			r.Codec = "MP1"
			if layer == 2 {
				r.Codec = "MP2"
			}
			r.Rate, r.Kbps, r.Channels = rate, speed, 2
			if h>>6&3 == 3 {
				r.Channels = 1
			}
			r.Millis = (end - start) * 8 / int64(speed)
			return nil
		}
		if h&0xffe00000 == 0xffe00000 && ver != 1 && layer == 1 && br > 0 && br < 15 && sr < 3 {
			rate := []int{44100, 48000, 32000}[sr]
			speed := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[br]
			samples := 1152
			side := 32
			mono := ((h >> 6) & 3) == 3
			if mono {
				side = 17
			}
			if ver != 3 {
				if ver == 0 {
					rate /= 4
				} else {
					rate /= 2
				}
				speed = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
				samples = 576
				side = 17
				if mono {
					side = 9
				}
			}
			r.Channels = 2
			if mono {
				r.Channels = 1
			}
			r.Kbps = speed
			r.Rate = rate
			r.Millis = (end - start) * 8 / int64(speed)
			x := side + 4
			if len(b) >= x+12 && (string(b[x:x+4]) == "Xing" || string(b[x:x+4]) == "Info") && be.Uint32(b[x+4:])&1 != 0 {
				r.Millis = int64(be.Uint32(b[x+8:])) * int64(samples) * 1000 / int64(rate)
				r.Kbps = 0
			} else if len(b) >= 54 && string(b[36:40]) == "VBRI" {
				r.Millis = int64(be.Uint32(b[50:])) * int64(samples) * 1000 / int64(rate)
				r.Kbps = 0
			}
			return nil
		}
		// MPA/MPGA also carry Layer I and II. Searching inside a valid
		// Layer II frame can mistake compressed data for a Layer III header.
		if r.Format != "MP3" {
			return errLayout
		}
		start++
		b = b[1:]
	}
	return errLayout
}

func readFLAC(r *Record, full bool) error {
	f, err := os.Open(r.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	r.identify(f)
	return flacBlocks(f, r, full, false)
}
func flacBlocks(f io.ReaderAt, r *Record, full, artOnly bool) error {
	var pic pictureFrame
	w := &window{f: f}
	h, e := readAt(w, 0, 4)
	if e != nil || string(h) != "fLaC" {
		return errLayout
	}
	pos := int64(4)
	var artIndex int
	for i := 0; i < 10000; i++ {
		hdr, e := readAt(w, pos, 4)
		if e != nil {
			return e
		}
		kind := hdr[0] & 127
		size := int64(be.Uint32(hdr) & 0xffffff)
		pos += 4
		if pos+size > r.Size {
			return errLayout
		}
		switch kind {
		case 0:
			if size != 34 {
				return errLayout
			}
			b, e := readAt(w, pos, 34)
			if e != nil {
				return e
			}
			x := be.Uint64(b[10:])
			r.Rate = int(x >> 44)
			r.Channels = int(x>>41)&7 + 1
			r.Bits = int(x>>36)&31 + 1
			if r.Rate == 0 {
				return errLayout
			}
			r.Millis = int64(x&0xfffffffff) * 1000 / int64(r.Rate)
		case 4:
			if artOnly || (!full && size > 8192) {
				if err := scanComments(w, pos, size, r, artOnly); err != nil {
					return err
				}
				break
			}
			b, e := readAt(w, pos, size)
			if e != nil {
				return e
			}
			if e = comments(b, r, full); e != nil {
				return e
			}
		case 6:
			if (artOnly || full) && !pic.front {
				if size < 4 {
					return errLayout
				}
				typ, e := readAt(w, pos, 4)
				if e != nil {
					return e
				}
				front := be.Uint32(typ) == 3
				if !r.HasCover || front {
					pic.choose(pos, size, front)
					r.CoverIndex = artIndex
				}
			}
			artIndex++
			r.HasCover = true
		}
		pos += size
		if hdr[0]&128 != 0 {
			if i == 0 && kind != 0 || r.Rate == 0 {
				return errLayout
			}
			if pic.size > 0 {
				b, err := readAt(w, pic.pos, pic.size)
				if err != nil {
					return err
				}
				r.Cover = flacArt(b)
			}
			return nil
		}
	}
	return errLayout
}
func flacArt(b []byte) []byte {
	if len(b) < 32 {
		return nil
	}
	i := 8 + int(be.Uint32(b[4:]))
	if i+4 > len(b) {
		return nil
	}
	i += 4 + int(be.Uint32(b[i:])) + 16
	if i+4 > len(b) {
		return nil
	}
	n := int(be.Uint32(b[i:]))
	if i+4+n > len(b) || n > MaxCover {
		return nil
	}
	return b[i+4 : i+4+n]
}
func comments(b []byte, r *Record, full bool) error {
	if len(b) < 8 {
		return errLayout
	}
	i := 4 + int(le.Uint32(b))
	if i+4 > len(b) {
		return errLayout
	}
	count := int(le.Uint32(b[i:]))
	i += 4
	for j := 0; j < count; j++ {
		if i+4 > len(b) {
			return errLayout
		}
		n := int(le.Uint32(b[i:]))
		i += 4
		if i+n > len(b) {
			return errLayout
		}
		key, val, ok := bytes.Cut(b[i:i+n], []byte("="))
		i += n
		if !ok || len(key) > 256 {
			continue
		}
		k := strings.ToUpper(string(key))
		if k == "METADATA_BLOCK_PICTURE" || k == "COVERART" {
			r.HasCover = true
			if full && r.Cover == nil {
				data, e := base64.StdEncoding.AppendDecode(nil, val)
				if e == nil {
					if k == "COVERART" {
						r.Cover = data
					} else {
						r.Cover = flacArt(data)
					}
				}
			}
			continue
		}
		if IsOriginal(k) && len(val) > 0 {
			r.HasLyrics = true
		}
		if !full && (k != "TITLE" && k != "ARTIST" && k != "ALBUM") {
			continue
		}
		if !utf8.Valid(val) {
			return errLayout
		}
		if len(val) > 0 {
			r.Tags[k] = append(r.Tags[k], string(val))
		}
	}
	return nil
}
