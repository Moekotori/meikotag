package dsd

import (
	"errors"
	"math/bits"
)

// Direct Stream Transfer, ISO/IEC 14496-3 subpart 10. All indices and
// table values are checked before use in the sample-rate decoding loop.
var errDST = errors.New("DST 帧数据不完整或参数不受支持")

type dstBits struct {
	src        []byte
	word       uint32
	n, missing int
}

func (r *dstBits) take(width int) int {
	for r.n < width {
		r.word <<= 8
		if len(r.src) > 0 {
			r.word |= uint32(r.src[0])
			r.src = r.src[1:]
		} else {
			r.missing += 8
		}
		r.n += 8
	}
	r.n -= width
	return int(r.word>>r.n) & ((1 << width) - 1)
}
func (r *dstBits) rice(k int) int {
	q := 0
	for r.take(1) == 0 {
		q++
		if q > 2048 || r.missing > 0 {
			return 1 << 20
		}
	}
	v := q<<k | r.take(k)
	if v > 0 && r.take(1) == 1 {
		return -v
	}
	return v
}

// Segment endpoints are byte aligned. References to a newly encountered
// table are encoded as the next available index.
type dstSegments struct {
	ends [8]int
	ids  [8]int
	n    int
}

func (r *dstBits) segments(dst []dstSegments, size, minimum, limit int) error {
	shared, unit := r.take(1) != 0, 0
	for ch := range dst {
		if shared && ch > 0 {
			dst[ch] = dst[0]
			continue
		}
		t := &dst[ch]
		used := 0
		for r.take(1) == 0 {
			if t.n >= limit-1 {
				return errDST
			}
			if unit == 0 {
				unit = r.take(bits.Len(uint(size - minimum)))
				if unit == 0 || unit > size-minimum {
					return errDST
				}
			}
			space := size - used - minimum
			part := unit * r.take(bits.Len(uint(space/unit)))
			if part < minimum || part > space {
				return errDST
			}
			used += part
			t.ends[t.n] = used
			t.n++
		}
		t.ends[t.n] = size
		t.n++
	}
	return nil
}

func (r *dstBits) mapping(dst []dstSegments) (int, error) {
	shared := r.take(1) != 0
	n := 1
	for ch := range dst {
		s := &dst[ch]
		if shared && ch != 0 {
			if s.n != dst[0].n {
				return 0, errDST
			}
			s.ids = dst[0].ids
			continue
		}
		for i := range s.n {
			if ch == 0 && i == 0 {
				continue
			}
			id := r.take(bits.Len(uint(n)))
			if id > n {
				return 0, errDST
			}
			if id == n {
				n++
			}
			if n > len(dst)*2 {
				return 0, errDST
			}
			s.ids[i] = id
		}
	}
	return n, nil
}

// Coefficients are signed 9-bit values. Probabilities use 1..128 and
// a constant one-entry table requires no further fields.
func (r *dstBits) table(values []int, filter bool) (int, error) {
	width := 6
	if filter {
		width = 7
	}
	n := 1 + r.take(width)
	if !filter && n == 1 {
		values[0] = 128
		return n, nil
	}
	plain := n
	if r.take(1) != 0 {
		plain = 1 + r.take(2)
		if plain > 3 || plain >= n {
			return 0, errDST
		}
	}
	for i := range plain {
		if filter {
			values[i] = (r.take(9) ^ 256) - 256
		} else {
			values[i] = r.take(7) + 1
		}
	}
	if plain == n {
		return n, nil
	}
	k := r.take(3)
	for i := plain; i < n; i++ {
		pred := values[i-1]
		switch plain {
		case 2:
			pred = 2*pred - values[i-2]
		case 3:
			if filter {
				pred = (9*pred + 5*values[i-2] - 6*values[i-3] + 3) >> 3
			} else {
				pred = 3*(pred-values[i-2]) + values[i-3]
			}
		}
		x := pred + r.rice(k)
		if filter && (x < -256 || x > 255) || !filter && (x < 1 || x > 128) {
			return 0, errDST
		}
		values[i] = x
	}
	return n, nil
}

type dstParams struct {
	filters, probs [6]dstSegments
	half           [6]bool
	nf, np         int
}

func (r *dstBits) params(ch, bytes int) (dstParams, error) {
	var p dstParams
	same := r.take(1) != 0
	if e := r.segments(p.filters[:ch], bytes, 128, 4); e != nil {
		return p, e
	}
	if same {
		p.probs = p.filters
	} else if e := r.segments(p.probs[:ch], bytes, 4, 8); e != nil {
		return p, e
	}
	reuse := r.take(1) != 0
	var e error
	p.nf, e = r.mapping(p.filters[:ch])
	if e != nil {
		return p, e
	}
	if reuse {
		for i := range ch {
			if p.filters[i].n != p.probs[i].n {
				return p, errDST
			}
			p.probs[i].ids = p.filters[i].ids
		}
		p.np = p.nf
	} else {
		p.np, e = r.mapping(p.probs[:ch])
		if e != nil {
			return p, e
		}
	}
	for i := range ch {
		p.half[i] = r.take(1) != 0
	}
	return p, nil
}
