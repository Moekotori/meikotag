package audition

import (
	"encoding/binary"
	"math"
)

func (d *sampleBlocks) adpcmLayout(b []byte) error {
	be, le := binary.BigEndian, binary.LittleEndian
	switch d.format {
	case "ALP", "TUN", "KVAG", "APM", "AUD":
		return d.imaLayout(b)
	case "VAG":
		if len(b) < 48 || string(b[:4]) != "VAGp" || be.Uint32(b[4:]) == 4 {
			return errSample
		}
		d.rate, d.ch = int(be.Uint32(b[16:])), 1
		n := int64(be.Uint32(b[12:]))
		if n%16 != 0 || n > d.size-48 {
			return errSample
		}
		d.next.offset, d.total, d.decode = 48, n/16*28, (*sampleBlocks).psx
	case "MSF":
		if len(b) < 64 || string(b[:3]) != "MSF" || be.Uint32(b[4:]) != 3 {
			return errSample
		}
		d.rate, d.ch = int(be.Uint32(b[16:])), int(be.Uint32(b[8:]))
		n := int64(be.Uint32(b[12:]))
		if n == math.MaxUint32 {
			n = d.size - 64
		}
		if d.ch < 1 || d.ch > 2 || n > d.size-64 || n%int64(d.ch*16) != 0 {
			return errSample
		}
		d.next.offset, d.total, d.decode = 64, n/int64(d.ch*16)*28, (*sampleBlocks).psx
	case "RSD":
		if len(b) < 128 || string(b[:3]) != "RSD" || string(b[4:8]) != "VAG " {
			return errSample
		}
		d.ch, d.rate = int(le.Uint32(b[8:])), int(le.Uint32(b[16:]))
		if d.ch < 1 || d.ch > 2 {
			return errSample
		}
		at := int64(2048)
		switch b[3] {
		case '2', '3':
			if interleave := le.Uint32(b[20:]); d.ch == 2 && interleave != 0 && interleave != 16 {
				return errSample
			}
			at = int64(le.Uint32(b[24:]))
		case '4', '6':
		default:
			return errSample
		}
		if at < 28 || at >= d.size || (d.size-at)%int64(d.ch*16) != 0 {
			return errSample
		}
		d.next.offset, d.total, d.decode = at, (d.size-at)/int64(d.ch*16)*28, (*sampleBlocks).psx
	case "ADX":
		if len(b) < 24 || be.Uint16(b) != 0x8000 || b[4] != 3 || b[5] != 18 || b[6] != 4 || b[19] != 0 {
			return errSample
		}
		d.ch, d.rate = int(b[7]), int(be.Uint32(b[8:]))
		d.next.offset, d.total = 4+int64(be.Uint16(b[2:])), int64(be.Uint32(b[12:]))
		if d.rate <= 0 || d.next.offset < 24 || d.next.offset+(d.total+31)/32*int64(18*d.ch) > d.size {
			return errSample
		}
		var magic [6]byte
		if _, e := d.file.ReadAt(magic[:], d.next.offset-6); e != nil || string(magic[:]) != "(c)CRI" {
			return errSample
		}
		a := math.Sqrt2 - math.Cos(2*math.Pi*float64(be.Uint16(b[16:]))/float64(d.rate))
		const gain = math.Sqrt2 - 1
		c := (a - math.Sqrt(max(0, (a+gain)*(a-gain)))) / gain
		d.coef = [2]int{int(math.RoundToEven(float64(float32(c * 8192)))), int(math.RoundToEven(float64(float32(-c * c * 4096))))}
		d.decode = (*sampleBlocks).adx
	default:
		return errSample
	}
	if d.ch < 1 || d.ch > 2 {
		return errSample
	}
	return nil
}

func (d *sampleBlocks) adx() (int, error) {
	n := int(min(4096, d.total-d.next.frame))
	b, e := d.take((n + 31) / 32 * 18 * d.ch)
	if e != nil {
		return 0, e
	}
	out := d.output(n)
	for base := 0; base < n; base += 32 {
		for ch := range d.ch {
			scale := int(binary.BigEndian.Uint16(b))
			if scale >= 0x8000 {
				return 0, errSample
			}
			s := &d.next.state[ch]
			for i := 0; i < min(n-base, 32); i++ {
				v := int(int8(b[2+i/2]<<uint((i&1)*4)) >> 4)
				x := clipped(v*scale + (s.prev*d.coef[0]+s.older*d.coef[1])>>12)
				s.prev, s.older = x, s.prev
				out[(base+i)*d.ch+ch] = float32(x) / 32768
			}
			b = b[18:]
		}
	}
	return n, nil
}

func (d *sampleBlocks) psx() (int, error) {
	n := int(min(28*128, d.total-d.next.frame))
	b, e := d.take(n / 28 * 16 * d.ch)
	if e != nil {
		return 0, e
	}
	out := d.output(n)
	filters := [...][2]int{{0, 0}, {60, 0}, {115, -52}, {98, -55}, {122, -60}}
	for base := 0; base < n; base += 28 {
		for ch := range d.ch {
			index, shift := b[0]>>4, b[0]&15
			if int(index) >= len(filters) {
				return 0, errSample
			}
			c := filters[index]
			s := &d.next.state[ch]
			for i := range 28 {
				v := int(int8(b[2+i/2]<<uint(4-4*(i&1))) >> 4)
				x := 0
				if b[1]&7 != 7 {
					x = (v<<12)>>shift + (s.prev*c[0]+s.older*c[1])/64
				}
				s.prev, s.older = clipped(x), s.prev
				out[(base+i)*d.ch+ch] = float32(s.prev) / 32768
			}
			b = b[16:]
		}
	}
	return n, nil
}

func (s *predictor) yamahaStep(v byte) float32 {
	step := max(127, s.index)
	gain := [...]int{230, 230, 230, 230, 307, 409, 512, 614}
	change := step * (int(v&7)*2 + 1) / 8
	if v&8 != 0 {
		change = -change
	}
	s.prev = clipped(s.prev + change)
	s.index = min(24576, max(127, step*gain[v&7]>>8))
	return float32(s.prev) / 32768
}

func (d *sampleBlocks) yamaha() (int, error) {
	b, e := d.take(int(min(4096, d.size-d.next.offset)))
	if e != nil {
		return 0, e
	}
	n := len(b) * 2 / d.ch
	out := d.output(n)
	for i, v := range b {
		out[2*i] = d.next.state[0].yamahaStep(v & 15)
		out[2*i+1] = d.next.state[d.ch-1].yamahaStep(v >> 4)
	}
	return n, nil
}
