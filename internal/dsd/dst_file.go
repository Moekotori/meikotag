package dsd

import (
	"context"
	"encoding/binary"
	"io"
	"os"
)

// DSDIFF stores variable-size, independently coded frames. Prefer a
// validated index, falling back to sparse offsets gathered during playback.
type dstFile struct {
	*os.File
	ctx                     context.Context
	base, end, count, table int64
	next, offset            int64
	points                  []int64
	block                   []byte
}

func OpenDST(ctx context.Context, path string, s Stream) (*Decoder, error) {
	if s.Rate < 2822400 || s.Rate > 11289600 || s.Rate%2822400 != 0 || s.Channels < 1 || s.Channels > 6 || s.Offset < 0 || s.Size < 32 || s.Samples <= 0 || s.Samples%int64(s.Rate/75) != 0 {
		return nil, errDST
	}
	count := s.Samples / int64(s.Rate/75)
	if count > s.Size/12 || count > 24*3600*75 {
		return nil, errDST
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	fi, e := f.Stat()
	if e != nil || s.Offset > fi.Size()-s.Size {
		f.Close()
		return nil, errDST
	}
	d := &dstFile{File: f, ctx: ctx, base: s.Offset, end: s.Offset + s.Size, count: count, table: s.Index, offset: s.Offset + 18, points: []int64{s.Offset + 18}}
	if s.Index < 0 || s.Index > fi.Size()-12*count {
		d.table = 0
	}
	return openFramed(ctx, s, d)
}

// Writers use offsets relative to the DST payload, absolute chunk
// addresses, or absolute sample addresses. Confirm the convention by
// matching the first DSTF and rechecking each destination header.
func (d *dstFile) indexed(i int64) (int64, bool) {
	if d.table == 0 {
		return 0, false
	}
	var item [12]byte
	if _, e := d.ReadAt(item[:], d.table); e != nil {
		return 0, false
	}
	first := int64(binary.BigEndian.Uint64(item[:]))
	if first != 18 && first != d.base+18 && first != d.base+30 && first != 30 {
		return 0, false
	}
	if _, e := d.ReadAt(item[:], d.table+i*12); e != nil {
		return 0, false
	}
	v := int64(binary.BigEndian.Uint64(item[:]))
	if v < first || v-first > d.end-d.base-30 {
		return 0, false
	}
	at := d.base + 18 + v - first
	if _, e := d.ReadAt(item[:], at); e != nil || string(item[:4]) != "DSTF" {
		return 0, false
	}
	return at, true
}

func (d *dstFile) Frame(i int64) ([]byte, bool, error) {
	if i < 0 || i >= d.count {
		return nil, true, io.EOF
	}
	const stride = 150
	if i != d.next {
		if at, ok := d.indexed(i); ok {
			d.next, d.offset = i, at
		} else {
			j := min(int(i/stride), len(d.points)-1)
			if d.next > i || d.next < int64(j*stride) {
				d.next, d.offset = int64(j*stride), d.points[j]
			}
		}
	}
	var h [12]byte
	skips := 0
	for d.offset <= d.end-12 {
		if e := d.ctx.Err(); e != nil {
			return nil, true, e
		}
		if _, e := d.ReadAt(h[:], d.offset); e != nil {
			return nil, true, e
		}
		n := int64(binary.BigEndian.Uint64(h[4:]))
		at := d.offset + 12
		if n < 0 || n > d.end-at {
			return nil, true, errDST
		}
		d.offset = at + n + n%2
		if string(h[:4]) != "DSTF" {
			skips++
			if skips > 16 {
				return nil, true, errDST
			}
			continue
		}
		skips = 0
		if n < 2 || n > 256<<10 {
			return nil, true, errDST
		}
		if d.next == int64(len(d.points)*stride) {
			d.points = append(d.points, at-12)
		}
		d.next++
		if d.next == i+1 {
			if cap(d.block) < int(n) {
				d.block = make([]byte, n)
			}
			if _, e := d.ReadAt(d.block[:n], at); e != nil {
				return nil, true, e
			}
			return d.block[:n], true, nil
		}
	}
	return nil, true, io.ErrUnexpectedEOF
}
