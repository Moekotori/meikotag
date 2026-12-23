package media

import (
	"bytes"
	"os"
	"strings"
)

// Creative Voice blocks can switch codecs or loop. For these layouts leave
// duration unset instead of treating the entire recording as linear PCM.
func readVOC(f *os.File, r *Record, head []byte) error {
	return inspectVOC(f, r, head, nil)
}

func inspectVOC(f *os.File, r *Record, head []byte, d *PCMDecoder) error {
	if len(head) < 26 || !bytes.HasPrefix(head, []byte("Creative Voice File\x1a")) || le.Uint16(head[24:]) != ^le.Uint16(head[22:])+0x1234 {
		return errLayout
	}
	pos := int64(le.Uint16(head[20:]))
	if pos < 26 || pos >= r.Size {
		return errLayout
	}
	r.Codec = "VOC"
	var pcm int64
	var rate, channels, bits int
	var extended, variable, gotAudio bool
	for i := 0; pos < r.Size; i++ {
		if i >= 4096 {
			return errLayout
		}
		b, err := headerAt(f, head, pos, min(16, r.Size-pos))
		if err != nil {
			return err
		}
		if b[0] == 0 {
			break
		}
		if len(b) < 4 {
			return errLayout
		}
		n := int64(le.Uint32(b) >> 8)
		pos += 4
		if n > r.Size-pos {
			return errLayout
		}
		switch b[0] {
		case 1, 9:
			var compression int
			length := n
			if b[0] == 9 {
				if n <= 12 {
					return errLayout
				}
				rate, channels, bits = int(le.Uint32(b[4:])), int(b[9]), int(b[8])
				compression = int(le.Uint16(b[10:]))
				length -= 12
			} else {
				if n <= 2 {
					return errLayout
				}
				if !extended {
					rate, channels = 1000000/(256-int(b[4])), 1
				}
				bits, compression = 8, int(b[5])
				length -= 2
			}
			extended = false
			if rate == 0 || rate > 768000 || channels < 1 || channels > 32 || bits < 1 || bits > 64 {
				return errLayout
			}
			if !gotAudio {
				r.Rate, r.Channels, r.Bits = rate, channels, bits
			}
			variable = variable || rate != r.Rate || bits != r.Bits || channels != r.Channels || compression != 0 && compression != 4 && compression != 6 && compression != 7
			if d != nil {
				codec := uint16(compression)
				switch {
				case compression == 0 && bits == 8, compression == 4 && bits == 16:
					codec = 1
				case (compression == 6 || compression == 7) && bits == 8:
				default:
					return errPCM
				}
				if gotAudio && d.codec != codec {
					return errPCM
				}
				d.codec = codec
				d.add(pos+n-length, length)
			}
			gotAudio = true
			pcm += length
		case 2:
			if !gotAudio {
				return errLayout
			}
			pcm += n
			if d != nil && n != 0 {
				d.add(pos, n)
			}
		case 3, 6, 7:
			variable = true
		case 4:
		case 5:
			if n > 0 && n <= 4096 {
				value, e := headerAt(f, head, pos, n)
				if e != nil {
					return e
				}
				r.setDiscTag("COMMENT", strings.TrimSpace(legacy(value)))
			}
		case 8:
			if n < 4 || b[7] > 1 {
				return errLayout
			}
			channels = int(b[7]) + 1
			rate = 256000000 / (65536 - int(le.Uint16(b[4:]))) / channels
			extended = true
		default:
			return errLayout
		}
		pos += n
	}
	if !gotAudio {
		return errLayout
	}
	if d != nil && variable {
		return errPCM
	}
	if !variable {
		r.Millis = pcm * 8000 / int64(r.Rate*r.Bits*r.Channels)
	}
	return nil
}
