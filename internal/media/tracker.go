package media

import (
	"os"
	"strconv"
)

// Module order, pattern and instrument counts bound the mandatory tables.
// Reject raw patterns and external-instrument songs without a module header.
func readTracker(f *os.File, r *Record, b []byte) error {
	if len(b) < 64 {
		return errLayout
	}
	r.Codec = r.Format
	var title []byte
	tempo := 0
	u16 := func(i int) int { return int(le.Uint16(b[i:])) }
	u32 := func(i int) int64 { return int64(be.Uint32(b[i:])) }
	switch r.Format {
	case "669":
		if len(b) < 497 || string(b[:2]) != "if" && string(b[:2]) != "JN" || b[110] > 64 || b[111] < 1 || b[111] > 128 || b[112] > 127 {
			return errLayout
		}
		offset := 497 + 25*int(b[110])
		size := int64(offset) + int64(b[111])*1536
		if offset > len(b) {
			return errLayout
		}
		for at := 497; at < offset; at += 25 {
			size += int64(le.Uint32(b[at+13:]))
		}
		if size > r.Size {
			return errLayout
		}
		title = b[2:38]
		r.setDiscTag("COMMENT", fixedField(b[38:110]))
	case "STM", "STX":
		switch string(b[20:28]) {
		case "!Scream!", "BMOD2STM", "WUZAMOD!", "SWavePro":
		default:
			return errLayout
		}
		if r.Format == "STM" {
			if b[28] != 26 || b[29] != 2 || b[30] != 2 || b[33] == 0 || b[33] > 64 || b[34] > 64 {
				return errLayout
			}
			orders := 64
			if b[31] >= 21 {
				orders = 128
			}
			if int64(1040+orders+int(b[33])*1024) > r.Size {
				return errLayout
			}
		} else if string(b[60:64]) != "SCRM" || u16(48) == 0 || u16(52) == 0 || u16(52) > 256 || int64(16*u16(32)+2*u16(48)) > r.Size {
			return errLayout
		}
		title = b[:20]
		r.setDiscTag("ENCODING", fixedField(b[20:28]))
	case "FAR":
		if len(b) < 98 || string(b[:4]) != "FAR\xfe" || string(b[44:47]) != "\r\n\x1a" {
			return errLayout
		}
		second := int64(98 + u16(96))
		offset := int64(u16(47))
		if offset < second+771 || offset >= r.Size {
			return errLayout
		}
		seq, e := headerAt(f, b, second, 771)
		if e != nil || seq[257] == 0 {
			return errLayout
		}
		for i := 259; i < 771; i += 2 {
			offset += int64(le.Uint16(seq[i:]))
		}
		if offset > r.Size {
			return errLayout
		}
		title = b[4:44]
	case "PTM":
		if len(b) < 608 || b[28] != 26 || string(b[44:48]) != "PTMF" || u16(32) < 1 || u16(32) > 256 || u16(36) < 1 || u16(36) > 128 || u16(38) < 1 || u16(38) > 32 || int64(608+80*u16(34)) > r.Size {
			return errLayout
		}
		title = b[:28]
	case "AMF":
		if string(b[:24]) == "ASYLUM Music Format V1.0" {
			if b[32] == 0 || b[34] > 64 || b[35] == 0 || b[36] == 0 || int64(2662+2048*int(b[35])) > r.Size {
				return errLayout
			}
			tempo = int(b[33])
			break
		}
		if string(b[:3]) != "AMF" || b[3] != 1 && (b[3] < 8 || b[3] > 14) || b[36] == 0 || b[37] == 0 || u16(38) == 0 {
			return errLayout
		}
		ch := 4
		if b[3] >= 9 {
			ch = int(b[40])
		}
		if ch < 1 || ch > 64 || int64(40+2*ch*int(b[37])+2*u16(38)) > r.Size {
			return errLayout
		}
		title = b[4:36]
	case "ULT":
		if string(b[:14]) != "MAS_UTrack_V00" || b[14] < '1' || b[14] > '4' {
			return errLayout
		}
		off := int64(48 + 32*int(b[47]))
		if off+259 >= r.Size {
			return errLayout
		}
		ins, e := headerAt(f, b, off, 1)
		if e != nil {
			return e
		}
		stride := int64(64)
		if b[14] == '4' {
			stride = 66
		}
		off += 1 + stride*int64(ins[0]) + 256
		if off+2 >= r.Size {
			return errLayout
		}
		p, e := headerAt(f, b, off, 2)
		if e != nil || p[0] > 63 {
			return errLayout
		}
		title = b[15:47]
	case "GDM":
		if len(b) < 157 || string(b[:4]) != "GDM\xfe" || string(b[71:75]) != "GMFS" {
			return errLayout
		}
		orders, patterns := int64(le.Uint32(b[118:])), int64(le.Uint32(b[123:]))
		if orders < 157 || orders+int64(b[122])+1 > r.Size || patterns < 157 || patterns+2 > r.Size {
			return errLayout
		}
		title = b[4:36]
		r.setDiscTag("ARTIST", fixedField(b[36:68]))
		tempo = int(b[115])
	case "IMF":
		if len(b) < 832 || string(b[60:64]) != "IM10" || u16(32) < 1 || u16(32) > 256 || u16(34) < 1 || u16(34) > 256 || b[48] == 0 || b[49] < 32 || b[50] > 64 {
			return errLayout
		}
		title, tempo = b[:32], int(b[49])
	case "MTN", "ICE":
		if len(b) < 1468 || string(b[1464:1468]) != "MTN\x00" && string(b[1464:1468]) != "IT10" || b[950] == 0 || b[950] > 128 || b[951] == 0 || int64(1468+256*int(b[951])) > r.Size {
			return errLayout
		}
		title = b[:20]
	case "DIGI":
		if len(b) < 1572 || string(b[:19]) != "DIGI Booster module" || b[25] < 1 || b[25] > 8 || b[47] > 127 {
			return errLayout
		}
		title = b[610:642]
	case "MDL":
		if len(b) < 102 || string(b[:4]) != "DMDL" || string(b[5:7]) != "IN" || le.Uint32(b[7:]) < 91 || int64(le.Uint32(b[7:]))+11 > r.Size {
			return errLayout
		}
		title = b[11:43]
		r.setDiscTag("ARTIST", fixedField(b[43:63]))
		tempo = int(b[69])
	case "DTM":
		if string(b[:4]) != "D.T." || u32(4) < 14 || u32(4)+16 > r.Size {
			return errLayout
		}
		title = b[22:min(int64(len(b)), 8+u32(4))]
		tempo = int(be.Uint16(b[16:]))
	case "DBM":
		if string(b[:4]) != "DBM0" || string(b[8:12]) != "NAME" || u32(12) < 1 || u32(12) > 256 || 16+u32(12)+18 > int64(len(b)) {
			return errLayout
		}
		at := 16 + u32(12)
		if string(b[at:at+4]) != "INFO" || u32(int(at)+4) < 10 || at+8+u32(int(at)+4) > r.Size {
			return errLayout
		}
		title = b[16:at]
	case "OKT":
		if string(b[:12]) != "OKTASONGCMOD" || u32(12) != 8 || string(b[24:28]) != "SAMP" || u32(28) != 1152 || r.Size < 1192 {
			return errLayout
		}
	case "EMOD":
		if string(b[:4]) != "FORM" || u32(4)+8 != r.Size || string(b[8:16]) != "EMODEMIC" || u32(16) < 44 || u32(16)+20 > r.Size {
			return errLayout
		}
		title = b[22:42]
		r.setDiscTag("ARTIST", fixedField(b[42:62]))
	default:
		return errLayout
	}
	r.setDiscTag("TITLE", fixedField(title))
	if tempo >= 32 && tempo <= 512 {
		r.setDiscTag("BPM", strconv.Itoa(tempo))
	}
	return nil
}
