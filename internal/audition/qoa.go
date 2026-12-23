package audition

import (
	"encoding/binary"
	"math"
)

// QOA packs twenty 3-bit residuals and a common 4-bit scale per slice.
// Generate the rounding table from the specification, once per process.
var qoaDelta = func() (a [16][8]int) {
	for i := range a {
		scale := math.Round(math.Pow(float64(i+1), 2.75))
		for j, n := range [...]float64{.75, 2.5, 4.5, 7} {
			value := int(math.Round(scale * n))
			a[i][2*j], a[i][2*j+1] = value, -value
		}
	}
	return
}()

func (d *sampleBlocks) qoa() (int, error) {
	be := binary.BigEndian
	h, e := d.take(8)
	if e != nil {
		return 0, e
	}
	n, size := int(be.Uint16(h[4:])), int(be.Uint16(h[6:]))
	if int(h[0]) != d.ch || int(be.Uint32(h)&0xffffff) != d.rate || n < 1 || n > 5120 || size != 8+d.ch*(16+8*((n+19)/20)) {
		return 0, errSample
	}
	if d.next.frame+int64(n) == d.total && d.next.offset+int64(size-8) != d.size {
		return 0, errSample
	}
	b, e := d.take(size - 8)
	if e != nil {
		return 0, e
	}
	out := d.output(n)
	for ch := range d.ch {
		var h, w [4]int32
		state := b[ch*16:]
		for i := range h {
			h[i] = int32(int16(be.Uint16(state[i*2:])))
			w[i] = int32(int16(be.Uint16(state[i*2+8:])))
		}
		for start := 0; start < n; start += 20 {
			code := be.Uint64(b[d.ch*16+8*(start/20*d.ch+ch):])
			step := qoaDelta[code>>60]
			for i := start; i < min(start+20, n); i++ {
				residue := int32(step[code>>57&7])
				code <<= 3
				var sum int32
				for j := range h {
					sum += w[j] * h[j]
					delta := residue >> 4
					if h[j] < 0 {
						delta = -delta
					}
					w[j] += delta
				}
				x := clipped(int(sum>>13) + int(residue))
				h[0], h[1], h[2], h[3] = h[1], h[2], h[3], int32(x)
				out[i*d.ch+ch] = float32(x) / 32768
			}
		}
	}
	return n, nil
}
