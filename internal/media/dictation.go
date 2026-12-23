package media

import "os"

func readDictation(_ *os.File, r *Record, b []byte) error {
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
		if len(b) < 2048 || string(b[:4]) != "\x03ds2" {
			return errLayout
		}
		r.setDiscTag("ARTIST", fixedField(b[12:28]))
		r.setDiscTag("COMMENT", fixedField(b[0x31e:0x35e]))
		switch b[1540] {
		case 0:
			return streamInfo(r, "DS2 SP", 12000, 1, 0)
		case 6:
			return streamInfo(r, "DS2 QP", 16000, 1, 0)
		}
	case "DSS":
		if len(b) < 1024 || b[0] != 2 && b[0] != 3 || string(b[1:4]) != "dss" || r.Size < (int64(b[0])+1)*512 {
			return errLayout
		}
		r.setDiscTag("ARTIST", fixedField(b[12:28]))
		r.setDiscTag("COMMENT", fixedField(b[0x31e:0x35e]))
		switch b[0x2a4] {
		case 0:
			return streamInfo(r, "DSS SP", 11025, 1, 0)
		case 2:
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
