package media

import "os"

func readDictation(f *os.File, r *Record, b []byte) error {
	switch r.Format {
	case "C2":
		if len(b) < 11 || string(b[:4]) != "\xc0\xde\xc2\x00" || b[4] < 8 || b[5] > 8 {
			return errLayout
		}
		block := [...]int64{8, 6, 8, 7, 7, 6, 4, 4, 4}[b[5]]
		if (r.Size-7)%block != 0 {
			return errLayout
		}
		frame := int64(320)
		if b[5] <= 1 {
			frame = 160
		}
		return streamInfo(r, "Codec2", 8000, 1, (r.Size-7)/block*frame)
	case "DS2":
		if len(b) < 2048 || string(b[1:4]) != "ds2" || b[0] != 1 && b[0] != 3 && b[0] != 7 {
			return errLayout
		}
		// Only the plain v3 layout has verified text slots.
		r.noEmbedded = b[0] != 3
		if !r.noEmbedded {
			r.setDiscTag("ARTIST", fixedField(b[12:28]))
			r.setDiscTag("COMMENT", fixedField(b[0x31e:0x35e]))
		}
		mode, e := ds2Mode(f, r.Size, b)
		if e != nil {
			return e
		}
		switch mode {
		case 0:
			return streamInfo(r, "DS2 SP", 12000, 1, 0)
		case 1:
			return streamInfo(r, "DSS SP VR", 11000, 1, 0)
		case 2, 4:
			return streamInfo(r, "G.723.1", 8000, 1, 0)
		case 3:
			return streamInfo(r, "DS2 SP", 12000, 1, 0)
		case 6:
			return streamInfo(r, "DS2 QP", 16000, 1, 0)
		case 7:
			return streamInfo(r, "DS2 QP7", 16000, 1, 0)
		}
	case "DSS":
		if len(b) < 1024 || b[0] != 2 && b[0] != 3 && b[0] != 6 || string(b[1:4]) != "dss" || r.Size < (int64(b[0])+1)*512 {
			return errLayout
		}
		if b[0] == 6 {
			r.noEmbedded = true
			return streamInfo(r, "Grundig SP", 16000, 1, 0)
		}
		r.setDiscTag("ARTIST", fixedField(b[12:28]))
		r.setDiscTag("COMMENT", fixedField(b[0x31e:0x35e]))
		switch b[0x2a4] {
		case 0:
			return streamInfo(r, "DSS SP", 11000, 1, 0)
		case 1:
			return streamInfo(r, "DSS SP VR", 11000, 1, 0)
		case 2, 4:
			return streamInfo(r, "G.723.1", 8000, 1, 0)
		}
	case "AEA":
		if len(b) < 2260 || le.Uint32(b) != 2048 || (b[264] != 1 && b[264] != 2) {
			return errLayout
		}
		block := 212 * int64(b[264])
		if (r.Size-2048)%block != 0 {
			return errLayout
		}
		r.setDiscTag("TITLE", fixedField(b[4:260]))
		return streamInfo(r, "ATRAC1", 44100, int(b[264]), (r.Size-2048)/block*512)
	}
	return errLayout
}

// V7 may contain extra header pages. Require a sequence of audio-sector
// signatures instead of interpreting text or a file offset as a codec.
func ds2Mode(f *os.File, size int64, b []byte) (byte, error) {
	if b[0] != 7 {
		for at := 1536; at+512 <= len(b); at += 512 {
			if b[at+2] > 0 {
				return b[at+4], nil
			}
		}
		return b[1540], nil
	}
	h, e := headerAt(f, b, 0, min(size, 129*512))
	if e != nil {
		return 0, e
	}
	best, run, mode := 0, 0, byte(0)
	for at := 512; at+512 <= len(h); at += 512 {
		a := h[at:]
		if a[0] != 15 || a[2] == 0 || a[3] != 255 || a[5] != 255 || (a[4] > 4 && a[4] != 6 && a[4] != 7) {
			run = 0
			continue
		}
		run++
		if run > best {
			best, mode = run, h[at-(run-1)*512+4]
			if best == 4 {
				break
			}
		}
	}
	if best == 0 {
		return 0, errLayout
	}
	return mode, nil
}
