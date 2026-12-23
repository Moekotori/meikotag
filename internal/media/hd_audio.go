package media

import "os"

// Meridian Lossless Packing and TrueHD share access-unit framing. A
// major sync identifies the codec, sample clock, and presentation layout.
func readMLP(_ *os.File, r *Record, b []byte) error {
	if len(b) < 32 || be.Uint32(b[4:])&0xfffffffe != 0xf8726fba || be.Uint16(b)&0xfff < 16 {
		return errLayout
	}
	mlp := b[7] == 0xbb
	if mlp != (r.Format == "MLP") {
		return errLayout
	}
	bits := b[8] >> 4
	if mlp {
		r.Codec = "MLP"
		if bits > 2 {
			return errLayout
		}
		r.Bits = 16 + int(bits)*4
		bits = b[9] >> 4
		layout := b[11] & 31
		ch := [...]int{1, 2, 3, 4, 3, 4, 5, 3, 4, 5, 4, 5, 6, 4, 5, 4, 5, 6, 5, 5, 6}
		if int(layout) >= len(ch) {
			return errLayout
		}
		r.Channels = ch[layout]
	} else {
		r.Codec = "TrueHD"
		mask := be.Uint16(b[10:]) & 8191
		if mask == 0 {
			mask = uint16(be.Uint32(b[8:]) >> 15 & 31)
		}
		for i, n := range [...]int{2, 1, 1, 2, 2, 2, 2, 1, 1, 2, 2, 1, 1} {
			if mask&(1<<i) != 0 {
				r.Channels += n
			}
		}
	}
	if bits&7 > 3 || r.Channels == 0 {
		return errLayout
	}
	r.Rate = 48000
	if bits&8 != 0 {
		r.Rate = 44100
	}
	r.Rate <<= bits & 7
	span, count, e := walkFrames(b, r.Size, 4, func(p []byte) int {
		n := int(be.Uint16(p)&4095) * 2
		if n < 8 {
			return 0
		}
		return n
	})
	if e != nil {
		return e
	}
	r.Millis = frameDuration(r.Size, span, count, 40<<(bits&7), r.Rate)
	return nil
}

func readAC4(_ *os.File, r *Record, b []byte) error {
	_, _, e := walkFrames(b, r.Size, 7, func(p []byte) int {
		if be.Uint16(p)&0xfffe != 0xac40 {
			return 0
		}
		n, h := int(be.Uint16(p[2:])), 4
		if n == 65535 {
			n, h = int(be.Uint32(p[3:])&0xffffff), 7
		}
		if n < 4 {
			return 0
		}
		return h + n + int(p[1]&1)*2
	})
	if e != nil {
		return e
	}
	r.Codec = "AC-4"
	return nil
}

func readDTSHD(f *os.File, r *Record, b []byte) error {
	if len(b) < 16 {
		return errLayout
	}
	if string(b[:8]) != "DTSHDHDR" {
		core := dtsCore(b)
		if core.rate <= 0 || core.channels < 1 || core.size < 12 || int64(core.size+8) > r.Size {
			return errLayout
		}
		ext, e := headerAt(f, b, int64(core.size), 8)
		if e != nil || be.Uint32(ext) != 0x64582025 {
			return errLayout
		}
		r.Codec, r.Rate, r.Channels = "DTS-HD", core.rate, core.channels
		return nil
	}
	var offset int64
	for range 128 {
		if offset > r.Size-16 {
			return errLayout
		}
		chunk, e := headerAt(f, b, offset, 16)
		if e != nil {
			return e
		}
		offset += 16
		size := be.Uint64(chunk[8:])
		if size > uint64(r.Size-offset) {
			return errLayout
		}
		if string(chunk[:8]) == "STRMDATA" {
			if size < 16 {
				return errLayout
			}
			p, e := headerAt(f, b, offset, 16)
			if e != nil {
				return e
			}
			core := dtsCore(p)
			if core.rate > 0 && core.size >= 12 && uint64(core.size) <= size {
				r.Rate, r.Channels = core.rate, core.channels
			} else if be.Uint32(p) != 0x64582025 {
				return errLayout
			}
			r.Codec = "DTS-HD"
			return nil
		}
		offset += int64(size)
	}
	return errLayout
}

func readSPDIF(_ *os.File, r *Record, b []byte) error {
	if len(b) < 24 || le.Uint32(b) != 0x4e1ff872 {
		return errLayout
	}
	var raw [16]byte
	for i := 0; i < len(raw); i += 2 {
		raw[i], raw[i+1] = b[9+i], b[8+i]
	}
	var info surroundFrame
	switch b[4] & 31 {
	case 1:
		info = dolbyFrame(raw[:])
	case 11, 12, 13:
		info = dtsCore(raw[:])
	default:
		return errLayout
	}
	stride := info.samples * 4
	if info.size < 12 || info.rate == 0 || info.channels == 0 || stride < info.size+8 || int(le.Uint16(b[6:])) != info.size*8 || r.Size%int64(stride) != 0 {
		return errLayout
	}
	if len(b) >= stride+4 && le.Uint32(b[stride:]) != 0x4e1ff872 {
		return errLayout
	}
	r.Codec, r.Rate, r.Channels = "S/PDIF "+info.codec, info.rate, info.channels
	r.Millis = sampleTime(r.Size/4, r.Rate)
	return nil
}
