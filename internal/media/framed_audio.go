package media

import "os"

// Read complete frame lengths in the bounded header window. For a longer
// variable-rate stream this gives a duration estimate without a full scan.
func walkFrames(head []byte, size int64, minHeader int, frame func([]byte) int) (int, int, error) {
	pos, count := 0, 0
	for pos+minHeader <= len(head) {
		n := frame(head[pos:])
		if n < minHeader || int64(n) > size-int64(pos) {
			return 0, 0, errLayout
		}
		pos += n
		count++
	}
	if count == 0 || int64(pos) < size && int64(pos+minHeader) > size {
		return 0, 0, errLayout
	}
	return pos, count, nil
}

func frameDuration(size int64, span, count, samples, rate int) int64 {
	if rate <= 0 || span <= 0 || count <= 0 {
		return 0
	}
	return int64(float64(size)/float64(span)*float64(count)*float64(samples)*1000/float64(rate) + 0.5)
}

func readVoice(_ *os.File, r *Record, b []byte) error {
	switch r.Format {
	case "GSM":
		// Full-rate GSM 06.10, 160 samples per 33-byte frame. No
		// header, so require several consecutive frame sync nibbles.
		if r.Size < 99 || r.Size%33 != 0 {
			return errLayout
		}
		for i := 0; i < len(b); i += 33 {
			if b[i]>>4 != 13 {
				return errLayout
			}
		}
		r.Codec, r.Rate, r.Channels = "GSM", 8000, 1
		r.Millis = sampleTime(r.Size/33*160, 8000)
	case "ILBC":
		if len(b) < 9 {
			return errLayout
		}
		var ms, n int64
		switch string(b[:9]) {
		case "#!iLBC20\n":
			ms, n = 20, 38
		case "#!iLBC30\n":
			ms, n = 30, 50
		default:
			return errLayout
		}
		if r.Size <= 9 || (r.Size-9)%n != 0 {
			return errLayout
		}
		r.Codec, r.Rate, r.Channels = "iLBC", 8000, 1
		r.Millis = (r.Size - 9) / n * ms
	case "LC3":
		if len(b) < 18 || le.Uint16(b) != 0xcc1c {
			return errLayout
		}
		n := int(le.Uint16(b[2:]))
		us := int(le.Uint16(b[10:])) * 10
		r.Codec, r.Rate, r.Channels = "LC3", int(le.Uint16(b[4:]))*100, int(le.Uint16(b[8:]))
		if n < 18 || n%2 != 0 || n >= len(b) || r.Rate < 8000 || r.Rate > 96000 || r.Channels < 1 || r.Channels > 8 || us < 2500 || us > 10000 || us%2500 != 0 {
			return errLayout
		}
		total := r.Size - int64(n)
		span, count, e := walkFrames(b[n:], total, 2, func(p []byte) int {
			size := int(le.Uint16(p))
			if size == 0 || size > 8192 {
				return 0
			}
			return size + 2
		})
		if e != nil {
			return e
		}
		r.Millis = frameDuration(total, span, count, us, 1000000)
		if samples := le.Uint32(b[14:]); samples > 1 && samples != 0xffffffff {
			r.Millis = sampleTime(int64(samples), r.Rate)
		}
	default:
		return errLayout
	}
	return nil
}

func readSBC(_ *os.File, r *Record, b []byte) error {
	if len(b) < 4 {
		return errLayout
	}
	samples := 0
	span, count, e := walkFrames(b, r.Size, 4, func(p []byte) int {
		if p[0] == 0xad && p[1] == 0 && p[2] == 0 && p[0] == b[0] {
			r.Codec, r.Rate, r.Channels, samples = "mSBC", 16000, 1, 120
			return 57
		}
		if p[0] != 0x9c || p[0] != b[0] || p[1] != b[1] {
			return 0
		}
		subbands := 4 + int(p[1]&1)*4
		blocks := (int(p[1]>>4&3) + 1) * 4
		mode := p[1] >> 2 & 3
		channels, pool, joint := 2, int(p[2]), 0
		if pool < 2 || pool > 250 || mode <= 1 && pool > 16*subbands || mode > 1 && pool > 32*subbands {
			return 0
		}
		switch mode {
		case 0:
			channels = 1
		case 1:
			pool *= 2
		case 3:
			joint = subbands
		}
		r.Codec, r.Channels = "SBC", channels
		r.Rate = [...]int{16000, 32000, 44100, 48000}[p[1]>>6]
		samples = blocks * subbands
		return 4 + subbands*channels/2 + (joint+blocks*pool+7)/8
	})
	if e != nil {
		return e
	}
	r.Millis = frameDuration(r.Size, span, count, samples, r.Rate)
	return nil
}

func readQOA(_ *os.File, r *Record, b []byte) error {
	if len(b) < 16 || string(b[:4]) != "qoaf" {
		return errLayout
	}
	total := int64(be.Uint32(b[4:]))
	r.Codec, r.Channels, r.Rate = "QOA", int(b[8]), int(be.Uint32(b[8:])&0xffffff)
	if r.Channels < 1 || r.Channels > 8 || r.Rate <= 0 || r.Rate > 768000 {
		return errLayout
	}
	var seen int64
	span, _, err := walkFrames(b[8:], r.Size-8, 8, func(p []byte) int {
		n, size := int(be.Uint16(p[4:])), int(be.Uint16(p[6:]))
		if be.Uint32(p) != be.Uint32(b[8:]) || n < 1 || n > 5120 || size != 8+r.Channels*(16+8*((n+19)/20)) {
			return 0
		}
		seen += int64(n)
		return size
	})
	if err != nil {
		return err
	}
	if total > 0 {
		if seen > total || int64(span) == r.Size-8 && seen != total || int64(span) < r.Size-8 && seen >= total || r.Size-8 < (total+19)/20*8*int64(r.Channels) {
			return errLayout
		}
		r.Millis = sampleTime(total, r.Rate)
	}
	return nil
}

func readLATM(_ *os.File, r *Record, b []byte) error {
	if len(b) < 7 || b[3]&128 != 0 {
		return errLayout
	}
	span, count, e := walkFrames(b, r.Size, 3, func(p []byte) int {
		if p[0] != 0x56 || p[1]&0xe0 != 0xe0 {
			return 0
		}
		n := int(be.Uint16(p[1:]) & 0x1fff)
		if n < 2 {
			return 0
		}
		return n + 3
	})
	if e != nil || count < 2 && span < 8192 {
		return errLayout
	}
	r.Codec = "AAC-LATM"
	// Single-program StreamMuxConfig without extensions. Do not guess
	// SBR rates or channel layouts from an arbitrary bit offset.
	if be.Uint16(b[3:]) == 0x2000 && b[5]>>3 == 2 {
		r.Rate = [...]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350, 0, 0, 0}[be.Uint16(b[5:])>>7&15]
		ch := int(b[6] >> 3 & 15)
		if ch <= 6 {
			r.Channels = ch
		} else if ch == 7 {
			r.Channels = 8
		}
		samples := 1024
		if b[6]&4 != 0 {
			samples = 960
		}
		r.Millis = frameDuration(r.Size, span, count, samples, r.Rate)
	}
	return nil
}
