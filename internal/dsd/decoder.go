// Package dsd provides a seekable, bounded PCM preview for uncompressed
// DSF, DSDIFF and explicitly configured byte-interleaved DSD streams.
package dsd

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
)

type Stream struct {
	Offset, Size, Samples int64
	Index                 int64 // optional DSDIFF DSTI payload
	Rate, Channels, Block int
	LSB                   bool
}
type Decoder struct {
	ctx context.Context
	f   interface {
		io.ReaderAt
		io.Closer
	}
	src             Stream
	rate, step, nch int
	pos, length     int64
	weights         [][256]float32
	raw, planes     []byte
}

func Open(ctx context.Context, path string, s Stream) (*Decoder, error) {
	rate := 44100
	if s.Rate%rate != 0 {
		rate = 48000
	}
	if s.Rate < rate*32 || s.Rate > rate*512 || s.Rate%(rate*8) != 0 || s.Channels < 1 || s.Channels > 8 || s.Block < 1 || s.Block > 65536 || s.Size < 1 || s.Offset < 0 {
		return nil, errors.New("不支持的 DSD 布局")
	}
	size := s.Size / int64(s.Channels)
	if s.Block > 1 && s.Size%int64(s.Block*s.Channels) != 0 {
		return nil, errors.New("DSF 声道块不完整")
	}
	if s.Samples > 0 {
		size = min(size, s.Samples/8)
	}
	step := s.Rate / rate / 8
	if size < int64(step) {
		return nil, io.ErrUnexpectedEOF
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	fi, e := f.Stat()
	if e != nil || s.Offset > fi.Size()-s.Size {
		f.Close()
		return nil, io.ErrUnexpectedEOF
	}
	d := &Decoder{ctx: ctx, f: f, src: s, rate: rate, step: step, nch: min(2, s.Channels), length: size / int64(step)}
	d.filter()
	return d, nil
}

// Windowed sinc, centered at each output frame. Tabulate the signed sum
// for each byte instead of expanding a multi-MHz bitstream to floats.
func (d *Decoder) filter() {
	n := d.step * 12
	d.weights = make([][256]float32, n)
	cut := .40 / float64(d.step*8)
	gain := 0.0
	for i := 0; i < n; i++ {
		for j := 0; j < 8; j++ {
			k := float64(i*8 + j)
			x := k - float64(n*4) + .5
			w := 2 * math.Pi * k / float64(n*8-1)
			v := math.Sin(2*math.Pi*cut*x) / (math.Pi * x) * (.42 - .5*math.Cos(w) + .08*math.Cos(2*w))
			gain += v
			bit := byte(0x80 >> j)
			if d.src.LSB {
				bit = 1 << j
			}
			for b := 0; b < 256; b++ {
				if byte(b)&bit != 0 {
					d.weights[i][b] += float32(v)
				} else {
					d.weights[i][b] -= float32(v)
				}
			}
		}
	}
	for i := range d.weights {
		for j := range d.weights[i] {
			d.weights[i][j] /= float32(gain)
		}
	}
}
func (d *Decoder) SampleRate() int { return d.rate }
func (d *Decoder) Channels() int   { return d.nch }
func (d *Decoder) Len() int64      { return d.length }
func (d *Decoder) SetPosition(frame int64) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	d.pos = min(max(frame, 0), d.length)
	return nil
}
func (d *Decoder) Close() error { return d.f.Close() }

func (d *Decoder) Read(dst []float32) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	if d.pos >= d.length {
		return 0, io.EOF
	}
	frames := int(min(int64(min(len(dst)/d.nch, 2048)), d.length-d.pos))
	if frames == 0 {
		return 0, nil
	}
	width := (frames-1)*d.step + len(d.weights)
	first := d.pos*int64(d.step) - int64(len(d.weights)/2)
	begin := max(first, 0)
	end := min(first+int64(width), d.length*int64(d.step))
	block := int64(d.src.Block)
	base := begin / block * block
	last := (end + block - 1) / block * block
	n := int(last-base) * d.src.Channels
	if cap(d.raw) < n {
		d.raw = make([]byte, n)
	}
	if _, err := d.f.ReadAt(d.raw[:n], d.src.Offset+base*int64(d.src.Channels)); err != nil {
		return 0, err
	}
	if cap(d.planes) < width*d.nch {
		d.planes = make([]byte, width*d.nch)
	}
	for ch := 0; ch < d.nch; ch++ {
		data := d.planes[ch*width : (ch+1)*width]
		lead := int(begin - first)
		count := int(end - begin)
		if block == 1 {
			off := ch
			for i := 0; i < count; i++ {
				data[lead+i] = d.raw[off]
				off += d.src.Channels
			}
		} else {
			for off := begin; off < end; {
				inBlock := off % block
				from := ((off-base)/block*int64(d.src.Channels)+int64(ch))*block + inBlock
				size := min(end-off, block-inBlock)
				copy(data[off-first:], d.raw[from:from+size])
				off += size
			}
		}
		for k := 0; k < frames; k++ {
			off := k * d.step
			from := max(0, lead-off)
			until := min(len(d.weights), lead+count-off)
			sum := float32(0)
			for i := from; i < until; i++ {
				sum += d.weights[i][data[off+i]]
			}
			dst[k*d.nch+ch] = max(float32(-1), min(float32(1), sum))
		}
	}
	d.pos += int64(frames)
	return frames * d.nch, nil
}
