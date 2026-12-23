package dsd

import (
	"context"
	"io"
)

type frameSource interface {
	Frame(int64) ([]byte, bool, error)
	Close() error
}

// The FIR filter overlaps neighbouring frames. Cache the two most recent
// decoded frames so that an overlap never repeats a DST decode.
type framed struct {
	frameSource
	ctx       context.Context
	ch, bytes int
	index     [2]int64
	buf       [2][]byte
	scratch   *dstDecoder
}

func (f *framed) load(index int64) ([]byte, error) {
	if e := f.ctx.Err(); e != nil {
		return nil, e
	}
	slot := index & 1
	if f.index[slot] == index {
		return f.buf[slot], nil
	}
	data, dst, e := f.Frame(index)
	if e != nil {
		return nil, e
	}
	f.index[slot] = -1
	buf := f.buf[slot]
	if dst {
		if f.scratch == nil {
			f.scratch = new(dstDecoder)
		}
		if e = f.scratch.decode(buf, data, f.ch); e != nil {
			return nil, e
		}
	} else {
		if len(data) != len(buf) {
			return nil, io.ErrUnexpectedEOF
		}
		copy(buf, data)
	}
	f.index[slot] = index
	return buf, nil
}

func (f *framed) ReadAt(out []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errArea
	}
	n := 0
	for len(out) > 0 {
		frame, e := f.load(off / int64(f.bytes))
		if e != nil {
			return n, e
		}
		m := copy(out, frame[off%int64(f.bytes):])
		off += int64(m)
		n += m
		out = out[m:]
	}
	return n, nil
}

func openFramed(ctx context.Context, s Stream, source frameSource) (*Decoder, error) {
	f := &framed{frameSource: source, ctx: ctx, ch: s.Channels, bytes: s.Rate / 75 / 8 * s.Channels, index: [2]int64{-1, -1}}
	for i := range f.buf {
		f.buf[i] = make([]byte, f.bytes)
	}
	if _, e := f.load(0); e != nil {
		source.Close()
		return nil, e
	}
	s.Offset, s.Size = 0, s.Samples/8*int64(s.Channels)
	s.Block, s.LSB = 1, false
	d := &Decoder{ctx: ctx, f: f, src: s, rate: 44100, step: s.Rate / 44100 / 8, nch: min(2, s.Channels), length: s.Samples / int64(s.Rate/44100)}
	d.filter()
	return d, nil
}
