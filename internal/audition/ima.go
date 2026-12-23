package audition

import "encoding/binary"

func (d *sampleBlocks) imaLayout(b []byte) error {
	le := binary.LittleEndian
	switch d.format {
	case "KVAG":
		if string(b[:4]) != "KVAG" || int64(le.Uint32(b[4:])) != d.size-14 {
			return errSample
		}
		d.next.offset, d.ch, d.rate = 14, 1+int(le.Uint16(b[12:])), int(le.Uint32(b[8:]))
	case "ALP", "TUN":
		if len(b) < 16 || string(b[:4]) != "ALP " || string(b[8:14]) != "ADPCM\x00" {
			return errSample
		}
		d.next.offset, d.ch, d.rate = int64(le.Uint32(b[4:]))+8, int(b[15]), 22050
		if d.next.offset == 20 && len(b) >= 20 {
			d.rate = int(le.Uint32(b[16:]))
		} else if d.next.offset != 16 {
			return errSample
		}
	case "APM":
		if len(b) < 100 || le.Uint16(b) != 0x2000 || string(b[20:24]) != "vs12" || string(b[96:100]) != "DATA" || int64(le.Uint32(b[28:])) != d.size-100 {
			return errSample
		}
		d.next.offset, d.ch, d.rate = 100, int(le.Uint16(b[2:])), int(le.Uint32(b[4:]))
		for ch, off := range []int{56, 44} {
			pred, idx := int(int32(le.Uint32(b[off:]))), int(le.Uint32(b[off+4:]))
			if pred != clipped(pred) || idx > 88 {
				return errSample
			}
			d.next.state[ch] = predictor{prev: pred, index: idx}
		}
	case "AUD":
		if len(b) < 20 || int64(le.Uint32(b[2:])) != d.size-12 || b[10] < 2 || b[10] > 3 || b[11] != 99 {
			return errSample
		}
		d.next.offset, d.ch, d.rate = 12, 1+int(b[10]&1), int(le.Uint16(b))
		d.total = int64(le.Uint32(b[6:])) / int64(d.ch*2)
		d.decode = (*sampleBlocks).ima
		return nil
	default:
		return errSample
	}
	if d.ch < 1 || d.ch > 2 || d.size <= d.next.offset {
		return errSample
	}
	if d.format != "KVAG" && (d.size-d.next.offset)%int64(d.ch) != 0 {
		return errSample
	}
	d.total = (d.size - d.next.offset) * 2 / int64(d.ch)
	d.decode = (*sampleBlocks).ima
	return nil
}

var imaSteps = [...]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73,
	80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408,
	449, 494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411, 1552, 1707,
	1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484,
	7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350,
	22385, 24623, 27086, 29794, 32767,
}

type imaMode byte

const (
	quickTime imaMode = iota
	alp
	westwood
)

func (s *predictor) nibble(code byte, mode imaMode) float32 {
	mag := int(code & 7)
	step := imaSteps[s.index]
	s.index = min(88, max(0, s.index+[...]int{-1, -1, -1, -1, 2, 4, 6, 8}[mag]))
	var change int
	switch mode {
	case alp:
		change = step * mag >> 2
	case westwood:
		change = step * (mag*2 + 1) >> 3
	default:
		change = step >> 3
		if mag&4 != 0 {
			change += step
		}
		if mag&2 != 0 {
			change += step >> 1
		}
		if mag&1 != 0 {
			change += step >> 2
		}
	}
	if code&8 != 0 {
		change = -change
	}
	s.prev = clipped(s.prev + change)
	return float32(s.prev) / 32768
}

func (d *sampleBlocks) ima() (int, error) {
	mode := quickTime
	size := int(min(4096, d.size-d.next.offset))
	switch d.format {
	case "TUN", "ALP":
		mode = alp
	case "AUD":
		mode = westwood
		h, e := d.take(8)
		if e != nil {
			return 0, e
		}
		size = int(binary.LittleEndian.Uint16(h))
		if size == 0 || size%d.ch != 0 || binary.LittleEndian.Uint32(h[4:]) != 0xdeaf || int(binary.LittleEndian.Uint16(h[2:])) != size*4 {
			return 0, errSample
		}
	}
	b, e := d.take(size)
	if e != nil {
		return 0, e
	}
	n := size * 2 / d.ch
	out := d.output(n)
	if d.format == "KVAG" {
		for i, v := range b {
			out[2*i] = d.next.state[0].nibble(v>>4, mode)
			out[2*i+1] = d.next.state[d.ch-1].nibble(v&15, mode)
		}
	} else {
		for i, v := range b {
			ch := i % d.ch
			at := i*2 - ch
			if mode == westwood {
				v = v<<4 | v>>4
			}
			out[at] = d.next.state[ch].nibble(v>>4, mode)
			out[at+d.ch] = d.next.state[ch].nibble(v&15, mode)
		}
	}
	return n, nil
}
