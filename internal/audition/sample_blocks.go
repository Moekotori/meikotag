package audition

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sort"

	"meikotag/internal/media"
)

var errSample = errors.New("不支持的采样布局或不完整的音频块")

type predictor struct {
	prev, older, index int
}
type samplePoint struct {
	offset, frame int64
	state         [2]predictor
}

// The renderer only requests whole PCM frames. Keep one decoded block and
// a small, sparse index of predictor state. Seeking merely moves a cursor,
// so multiple UI seeks before the next read do no file I/O.
type sampleBlocks struct {
	ctx              context.Context
	file             *os.File
	size, total, pos int64
	rate, ch         int
	format           string
	layout           *media.SampleLayout
	coef             [2]int
	next             samplePoint
	points           []samplePoint
	step             int64
	data             []byte
	samples          []float32
	beg              int64
	decode           func(*sampleBlocks) (int, error)
}

func openBlocks(ctx context.Context, f *os.File, format string) (*sampleBlocks, error) {
	fi, e := f.Stat()
	if e != nil {
		return nil, e
	}
	d := &sampleBlocks{file: f, ctx: ctx, size: fi.Size(), format: format}
	var head [128]byte
	b := head[:min(fi.Size(), int64(len(head)))]
	if len(b) < 14 {
		return nil, errSample
	}
	if _, e = f.ReadAt(b, 0); e != nil {
		return nil, e
	}
	switch format {
	case "WAV", "WAVE", "BWF", "W64", "RF64", "BW64", "CAF", "8SVX", "IFF":
		if e = d.audioLayout(); e != nil {
			return nil, e
		}
	case "MMF", "SMAF":
		w, e := media.ReadSMAFWave(f)
		if e != nil {
			return nil, e
		}
		d.next.offset, d.size, d.rate, d.ch = w.Offset, w.Offset+w.Size, w.Rate, w.Channels
		d.total = w.Size * 2 / int64(w.Channels)
		d.decode = (*sampleBlocks).yamaha
	case "QOA":
		if len(b) < 16 || string(b[:4]) != "qoaf" {
			return nil, errSample
		}
		d.rate, d.ch = int(binary.BigEndian.Uint32(b[8:])&0xffffff), int(b[8])
		d.total = int64(binary.BigEndian.Uint32(b[4:]))
		if d.total == 0 {
			d.total = -1
		}
		d.next.offset, d.decode = 8, (*sampleBlocks).qoa
	default:
		if e = d.adpcmLayout(b); e != nil {
			return nil, e
		}
	}
	if d.rate < 1 || d.rate > 768000 || d.ch < 1 || d.ch > 8 || d.total == 0 || d.next.offset >= d.size {
		return nil, errSample
	}
	d.step = int64(d.rate) * 2
	d.points = []samplePoint{d.next}
	if e = d.advance(); e != nil {
		return nil, e
	}
	return d, nil
}

func (d *sampleBlocks) SampleRate() int { return d.rate }
func (d *sampleBlocks) Channels() int   { return d.ch }
func (d *sampleBlocks) Len() int64      { return d.total }
func (d *sampleBlocks) Close() error    { return d.file.Close() }
func (d *sampleBlocks) SetPosition(frame int64) error {
	if frame < 0 || d.total >= 0 && frame > d.total {
		return io.EOF
	}
	d.pos = frame
	return nil
}
func (d *sampleBlocks) take(n int) ([]byte, error) {
	if n <= 0 || n > 128<<10 || int64(n) > d.size-d.next.offset {
		return nil, errSample
	}
	if cap(d.data) < n {
		d.data = make([]byte, n)
	}
	b := d.data[:n]
	if _, e := d.file.ReadAt(b, d.next.offset); e != nil {
		return nil, e
	}
	d.next.offset += int64(n)
	return b, nil
}
func (d *sampleBlocks) output(n int) []float32 {
	n *= d.ch
	if cap(d.samples) < n {
		d.samples = make([]float32, n)
	}
	d.samples = d.samples[:n]
	return d.samples
}
func (d *sampleBlocks) advance() error {
	if e := d.ctx.Err(); e != nil {
		return e
	}
	if d.next.frame == d.total {
		return io.EOF
	}
	if d.next.offset >= d.size {
		if d.total < 0 {
			return io.EOF
		}
		return io.ErrUnexpectedEOF
	}
	if (d.layout == nil || d.layout.PerBlock == 0 || d.layout.Codec == "IMA4") && d.next.frame-d.points[len(d.points)-1].frame >= d.step {
		if len(d.points) >= 4096 {
			for i := 0; i < len(d.points); i += 2 {
				d.points[i/2] = d.points[i]
			}
			d.points = d.points[:len(d.points)/2]
			d.step *= 2
		}
		d.points = append(d.points, d.next)
	}
	prev := d.next
	n, e := d.decode(d)
	if e != nil || n <= 0 || n*d.ch > len(d.samples) || d.total >= 0 && prev.frame+int64(n) > d.total {
		d.next = prev
		d.beg = d.next.frame
		if e != nil {
			return e
		}
		return errSample
	}
	d.beg = prev.frame
	d.next.frame += int64(n)
	return nil
}
func (d *sampleBlocks) Read(out []float32) (int, error) {
	done := 0
	for len(out) >= d.ch {
		if e := d.ctx.Err(); e != nil {
			return done, e
		}
		if d.total >= 0 && d.pos >= d.total {
			return done, io.EOF
		}
		if d.pos < d.beg || d.pos >= d.next.frame {
			if a := d.layout; a != nil && a.PerBlock > 0 && a.Codec != "IMA4" {
				block := d.pos / int64(a.PerBlock)
				d.next = samplePoint{frame: block * int64(a.PerBlock), offset: a.Offset + block*int64(a.Block)}
			} else if d.pos < d.beg || d.pos > d.next.frame && d.next.frame < d.points[len(d.points)-1].frame {
				i := sort.Search(len(d.points), func(i int) bool { return d.points[i].frame > d.pos }) - 1
				if d.pos < d.beg || d.points[i].frame > d.next.frame {
					d.next = d.points[i]
				}
			}
			for d.pos >= d.next.frame {
				if e := d.advance(); e != nil {
					return done, e
				}
			}
		}
		n := int(min(int64(len(out)/d.ch), d.next.frame-d.pos))
		at := int(d.pos-d.beg) * d.ch
		copy(out, d.samples[at:at+n*d.ch])
		d.pos += int64(n)
		done += n * d.ch
		out = out[n*d.ch:]
	}
	return done, nil
}

func clipped(v int) int { return min(32767, max(-32768, v)) }
