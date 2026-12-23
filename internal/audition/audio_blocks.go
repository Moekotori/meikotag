package audition

import (
	"encoding/binary"
	"meikotag/internal/media"
)

func (d *sampleBlocks) audioLayout() error {
	a, e := media.ReadSampleLayout(d.file, d.format)
	if e != nil {
		return e
	}
	d.layout = &a
	d.ch, d.rate, d.total = a.Channels, a.Rate, a.Frames
	d.next.offset, d.size = a.Offset, a.Offset+a.Size
	if a.Codec == "IMA4" {
		d.decode = (*sampleBlocks).ima4
		return nil
	}
	if a.PerBlock != 0 {
		d.decode = (*sampleBlocks).packed
		return nil
	}
	d.next.offset, d.size = a.Offset+2, a.Offset+a.Plane
	d.decode = (*sampleBlocks).deltas
	for ch := range d.ch {
		var h [2]byte
		if _, e = d.file.ReadAt(h[:], a.Offset+int64(ch)*a.Plane); e != nil {
			return e
		}
		d.next.state[ch].prev = int(int8(h[1]))
	}
	return nil
}

func (d *sampleBlocks) deltas() (int, error) {
	table := [...]int{-34, -21, -13, -8, -5, -3, -2, -1, 0, 1, 2, 3, 5, 8, 13, 21}
	if d.layout.Codec == "8SVX Exponential" {
		table = [...]int{-128, -64, -32, -16, -8, -4, -2, -1, 0, 1, 2, 4, 8, 16, 32, 64}
	}
	at := d.next.offset
	b, e := d.take(int(min(4096, d.size-at)))
	if e != nil {
		return 0, e
	}
	out := d.output(len(b) * 2)
	for ch := range d.ch {
		if ch != 0 {
			if _, e = d.file.ReadAt(b, at+d.layout.Plane); e != nil {
				return 0, e
			}
		}
		v := d.next.state[ch].prev
		for i, n := range b {
			v = min(127, max(-128, v+table[n&15]))
			out[2*i*d.ch+ch] = float32(v) / 128
			v = min(127, max(-128, v+table[n>>4]))
			out[(2*i+1)*d.ch+ch] = float32(v) / 128
		}
		d.next.state[ch].prev = v
	}
	return len(b) * 2, nil
}

func (d *sampleBlocks) packed() (int, error) {
	a := d.layout
	b, e := d.take(a.Block)
	if e != nil {
		return 0, e
	}
	out := d.output(a.PerBlock)
	switch a.Codec {
	case "IMA ADPCM":
		for ch := range d.ch {
			head := b[4*ch:]
			pred := predictor{prev: int(int16(binary.LittleEndian.Uint16(head))), index: int(head[2])}
			if pred.index > 88 {
				return 0, errSample
			}
			out[ch] = float32(pred.prev) / 32768
			at := d.ch + ch
			for pos := 4 * (d.ch + ch); pos < len(b); pos += 4 * d.ch {
				for _, v := range b[pos : pos+4] {
					out[at] = pred.nibble(v&15, quickTime)
					out[at+d.ch] = pred.nibble(v>>4, quickTime)
					at += d.ch * 2
				}
			}
		}
	case "MS ADPCM":
		if e = d.msBlock(b, out); e != nil {
			return 0, e
		}
	default:
		return 0, errSample
	}
	return int(min(int64(a.PerBlock), d.total-d.next.frame)), nil
}

func (d *sampleBlocks) msBlock(b []byte, out []float32) error {
	c := d.ch
	for ch := range c {
		id := int(b[ch])
		if id >= len(d.layout.Coefficients) {
			return errSample
		}
		weights := d.layout.Coefficients[id]
		word := func(at int) int { return int(int16(binary.LittleEndian.Uint16(b[at+ch*2:]))) }
		step, recent, prior := word(c), word(3*c), word(5*c)
		if step < 0 {
			return errSample
		}
		out[ch], out[c+ch] = float32(prior)/32768, float32(recent)/32768
		for at := ch; at < len(out)-2*c; at += c {
			v := b[c*7+at/2] >> uint(4-4*(at&1)) & 15
			delta := int(int8(v<<4)>>4) * step
			predicted := (recent*weights[0] + prior*weights[1]) >> 8
			recent, prior = clipped(predicted+delta), recent
			gain := [...]int{230, 230, 230, 230, 307, 409, 512, 614, 768, 614, 512, 409, 307, 230, 230, 230}
			step = min(0x7fffffff/768, max(16, step*gain[v]>>8))
			out[at+2*c] = float32(recent) / 32768
		}
	}
	return nil
}

// QuickTime IMA headers store only the upper nine predictor bits. Reuse
// the precise previous state when it agrees with the packet's hint.
func (d *sampleBlocks) ima4() (int, error) {
	n := int(min(4096, d.total-d.next.frame))
	b, e := d.take((n + 63) / 64 * d.layout.Block)
	if e != nil {
		return 0, e
	}
	out := d.output((n + 63) &^ 63)
	for base := 0; base < n; base += 64 {
		for ch := range d.ch {
			h := int(int16(binary.BigEndian.Uint16(b)))
			prev, index := h&^127, h&127
			if index > 88 {
				return 0, errSample
			}
			pred := &d.next.state[ch]
			if diff := pred.prev - prev; pred.index != index || diff < -127 || diff > 127 {
				pred.prev, pred.index = prev, index
			}
			for i, v := range b[2:34] {
				at := (base+2*i)*d.ch + ch
				out[at] = pred.nibble(v&15, quickTime)
				out[at+d.ch] = pred.nibble(v>>4, quickTime)
			}
			b = b[34:]
		}
	}
	return n, nil
}
