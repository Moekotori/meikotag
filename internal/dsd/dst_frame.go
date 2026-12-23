package dsd

import "math/bits"

type dstFilter struct {
	order   int
	weights [16][256]int16
}

// Tabulate the dot product for each byte of one-bit filter history.
// Flipping one zero to a one adds twice the corresponding coefficient.
func (f *dstFilter) prepare(coeff []int) {
	f.order = len(coeff)
	for i := range f.weights {
		t := &f.weights[i]
		if len(coeff) == 0 {
			clear(t[:])
			continue
		}
		var delta [8]int16
		t[0] = 0
		n := min(len(coeff), 8)
		for bit, v := range coeff[:n] {
			t[0] -= int16(v)
			delta[bit] = int16(2 * v)
		}
		for j := 1; j < 256; j++ {
			t[j] = t[j&(j-1)] + delta[bits.TrailingZeros8(byte(j))]
		}
		coeff = coeff[n:]
	}
}

type dstRange struct {
	width, code int
}

// Split the interval using the DST approximation to width / 256.
func (a *dstRange) bit(r *dstBits, prob int) uint64 {
	bound := a.width - ((a.width>>8)|((a.width>>7)&1))*prob
	var out uint64
	if a.code >= bound {
		a.code -= bound
		a.width -= bound
	} else {
		a.width = bound
		out = 1
	}
	if a.width < 2048 {
		shift := 12 - bits.Len(uint(a.width))
		a.width <<= shift
		a.code = (a.code << shift) | r.take(shift)
	}
	return out
}

type dstChannel struct {
	latest, older uint64
	filter        *dstFilter
	prob          []int
	halfUntil     int
	fi, pi        int
}

func (c *dstChannel) predict() int {
	lo, hi := c.latest, c.older
	w := &c.filter.weights
	var sum int16
	for i := range 8 {
		sum += w[i][byte(lo)] + w[i+8][byte(hi)]
		lo >>= 8
		hi >>= 8
	}
	return int(sum)
}

// Scratch belongs to one playing stream, and is reused between frames.
type dstDecoder struct {
	filters [12]dstFilter
	prob    [12][64]int
	count   [12]int
}

func (d *dstDecoder) decode(out, in []byte, ch int) error {
	if ch < 1 || ch > 6 || len(out)%ch != 0 || len(out)/ch < 128 || len(in) < 2 {
		return errDST
	}
	if in[0]&0x80 == 0 {
		if in[0]&63 != 0 || len(in) != 1+len(out) {
			return errDST
		}
		copy(out, in[1:])
		return nil
	}
	size := len(out) / ch
	r := dstBits{src: in}
	r.take(1)
	p, e := r.params(ch, size)
	if e != nil {
		return e
	}
	var coeff [128]int
	var initial int
	for i := range p.nf {
		n, e := r.table(coeff[:], true)
		if e != nil {
			return e
		}
		if i == 0 {
			initial = int(bits.Reverse8(byte(coeff[0]))>>1) + 1
		}
		d.filters[i].prepare(coeff[:n])
	}
	for i := range p.np {
		n, e := r.table(d.prob[i][:], false)
		if e != nil {
			return e
		}
		d.count[i] = n
	}
	if r.take(1) != 0 || r.missing != 0 {
		return errDST
	}
	coder := dstRange{4095, r.take(12)}
	if r.missing != 0 {
		return errDST
	}
	coder.bit(&r, initial)
	var channels [6]dstChannel
	for i := range ch {
		c := &channels[i]
		c.latest, c.older = 0xaaaaaaaaaaaaaaaa, 0xaaaaaaaaaaaaaaaa
		if p.half[i] {
			c.halfUntil = d.filters[p.filters[i].ids[0]].order
		}
	}
	voices := channels[:ch]
	for pos := range size {
		for i := range voices {
			c := &voices[i]
			f, t := &p.filters[i], &p.probs[i]
			if pos == 0 || pos == f.ends[c.fi] {
				if pos != 0 {
					c.fi++
				}
				c.filter = &d.filters[f.ids[c.fi]]
			}
			if pos == 0 || pos == t.ends[c.pi] {
				if pos != 0 {
					c.pi++
				}
				id := t.ids[c.pi]
				c.prob = d.prob[id][:d.count[id]]
			}
		}
		for bit := range 8 {
			for i := range voices {
				c := &voices[i]
				v := c.predict()
				res := uint64(0)
				if v < 0 {
					v = -v
					res = 1
				}
				prob := 128
				if pos*8+bit >= c.halfUntil {
					prob = c.prob[min(v>>3, len(c.prob)-1)]
				}
				next := res ^ coder.bit(&r, prob)
				c.older = c.older<<1 | c.latest>>63
				c.latest = c.latest<<1 | next
			}
		}
		for i := range voices {
			out[pos*ch+i] = byte(voices[i].latest)
		}
		if r.missing-r.n > 12 {
			return errDST
		}
	}
	if len(r.src) > 1 {
		return errDST
	}
	return nil
}
