package media

import "os"

type surroundFrame struct {
	codec                         string
	size, rate, channels, samples int
}

// Validate consecutive complete frame boundaries in the read window. The
// time for a longer variable-rate elementary stream is an estimate.
func readSurround(_ *os.File, r *Record, head []byte) error {
	parse := dolbyFrame
	if r.Format == "DTS" {
		parse = dtsCore
	}
	var pos, samples int
	for pos+12 <= len(head) {
		frame := parse(head[pos:])
		if frame.size < 12 || int64(pos+frame.size) > r.Size || frame.rate == 0 || frame.channels == 0 {
			return errLayout
		}
		if pos == 0 {
			r.Rate, r.Channels, r.Codec = frame.rate, frame.channels, frame.codec
		} else if frame.rate != r.Rate || frame.codec != r.Codec {
			return errLayout
		}
		pos += frame.size
		samples += frame.samples
	}
	if pos == 0 || int64(pos) < r.Size && int64(pos)+12 > r.Size {
		return errLayout
	}
	r.Millis = int64(float64(r.Size)*float64(samples)*1000/float64(pos*r.Rate) + 0.5)
	return nil
}

func dolbyFrame(b []byte) surroundFrame {
	if be.Uint16(b) != 0x0b77 {
		return surroundFrame{}
	}
	rates := [...]int{48000, 44100, 32000, 0}
	ch := [...]int{2, 1, 2, 3, 3, 4, 4, 5}
	id := b[5] >> 3
	code := b[4] >> 6
	if id > 16 {
		return surroundFrame{}
	}
	if id > 10 {
		// Only count independent substreams. Dependent frames on the
		// same clock would otherwise double the reported duration.
		if b[2]&0xc0 != 0 || b[2]&0x38 != 0 {
			return surroundFrame{}
		}
		sz := 2 * (int(be.Uint16(b[2:])&0x7ff) + 1)
		blocks := [...]int{1, 2, 3, 6}[(b[4]>>4)&3]
		rate := rates[code]
		if code == 3 {
			rate = rates[(b[4]>>4)&3] / 2
			blocks = 6
		}
		return surroundFrame{"E-AC-3", sz, rate, ch[(b[4]>>1)&7] + int(b[4]&1), 256 * blocks}
	}
	idx := b[4] & 63
	if code == 3 || idx > 37 {
		return surroundFrame{}
	}
	kbps := [...]int{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 448, 512, 576, 640}[idx>>1]
	size := 4 * kbps
	switch code {
	case 1:
		size = 2 * (kbps*320/147 + int(idx&1))
	case 2:
		size = 6 * kbps
	}
	mode := b[6] >> 5
	// Mix-level fields precede the LFE flag in some channel modes.
	shift := [...]byte{4, 4, 2, 2, 2, 0, 2, 0}[mode]
	return surroundFrame{"AC-3", size, rates[code] >> (max(id, 8) - 8), ch[mode] + int((b[6]>>shift)&1), 1536}
}

func dtsCore(b []byte) surroundFrame {
	var swapped [12]byte
	if be.Uint32(b) == 0xfe7f0180 {
		for i := 0; i < 12; i += 2 {
			swapped[i], swapped[i+1] = b[i+1], b[i]
		}
		b = swapped[:]
	}
	if be.Uint32(b) != 0x7ffe8001 || b[4]&0x7c != 0x7c || b[9]&16 != 0 {
		return surroundFrame{}
	}
	blocks := 1 + int(be.Uint16(b[4:])>>2&127)
	size := 1 + int(be.Uint32(b[4:])>>4&0x3fff)
	mode := be.Uint16(b[7:]) >> 6 & 63
	rate := [...]int{0, 8000, 16000, 32000, 0, 0, 11025, 22050, 44100, 0, 0, 12000, 24000, 48000, 96000, 192000}[b[8]>>2&15]
	lfe := b[10] >> 1 & 3
	if blocks%8 != 0 || size < 96 || mode > 15 || lfe == 3 {
		return surroundFrame{}
	}
	ch := [...]int{1, 2, 2, 2, 2, 3, 3, 4, 4, 5, 6, 6, 6, 7, 8, 8}[mode]
	if lfe != 0 {
		ch++
	}
	return surroundFrame{"DTS", size, rate, ch, blocks * 32}
}
