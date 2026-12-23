package media

import "os"

// Wii files use a fixed directory. NintendoWare's C/F variants store
// section IDs and may change byte order independently of the extension.
func readNintendo(f *os.File, r *Record, b []byte) error {
	if len(b) < 32 {
		return errLayout
	}
	var order byteOrder
	switch be.Uint16(b[4:]) {
	case 0xfeff:
		order = be
	case 0xfffe:
		order = le
	default:
		return errLayout
	}
	magic := string(b[:4])
	if magic == "BWAV" {
		return readBWAV(r, b)
	}
	if magic != "RWAV" && magic != "CWAV" && magic != "FWAV" && magic != "RSTM" && magic != "CSTM" && magic != "FSTM" {
		return errLayout
	}
	u32 := func(i int) int64 { return int64(order.Uint32(b[i:])) }
	info, data := int64(0), int64(0)
	label := "INFO"
	if magic[0] == 'R' {
		if u32(8) != r.Size || order.Uint16(b[14:]) < 2 {
			return errLayout
		}
		info, data = u32(16), u32(24)
		if magic == "RSTM" {
			label = "HEAD"
			if len(b) < 40 || order.Uint16(b[14:]) < 3 {
				return errLayout
			}
			data = u32(32)
		}
	} else {
		count := int(order.Uint16(b[16:]))
		if u32(12) != r.Size || count < 2 || count > 32 || len(b) < 20+12*count || int(order.Uint16(b[6:])) < 20+12*count {
			return errLayout
		}
		for i := 20; i < 20+12*count; i += 12 {
			at, n := u32(i+4), u32(i+8)
			switch order.Uint16(b[i:]) {
			case 0x4000, 0x7000:
				info = at
			case 0x4002, 0x7001:
				data = at
			default:
				continue
			}
			if at < int64(20+12*count) || n < 8 || at+n > r.Size {
				return errLayout
			}
		}
	}
	needed := int64(32)
	if magic[1] == 'S' {
		needed = 48
	}
	if info < 32 || data < info+needed || data+8 >= r.Size {
		return errLayout
	}
	h, e := headerAt(f, b, info, needed)
	if e != nil || string(h[:4]) != label || int64(order.Uint32(h[4:])) < needed || int64(order.Uint32(h[4:])) > data-info {
		return errLayout
	}
	p, e := headerAt(f, b, data, 8)
	if e != nil || string(p[:4]) != "DATA" || order.Uint32(p[4:]) <= 8 || int64(order.Uint32(p[4:])) > r.Size-data {
		return errLayout
	}
	codec := h[8]
	rate, ch := int(order.Uint32(h[12:])), int(order.Uint32(h[28:]))
	total := int64(order.Uint32(h[20:]))
	switch magic {
	case "RSTM", "CSTM", "FSTM":
		codec, ch, rate, total = h[32], int(h[34]), int(order.Uint32(h[36:])), int64(order.Uint32(h[44:]))
		if magic == "RSTM" {
			rate = int(order.Uint16(h[36:]))
		}
	case "RWAV":
		ch, rate = int(h[10]), int(order.Uint16(h[12:]))
		if codec == 2 {
			total = total/16*14 + max(0, total%16-2)
		}
	}
	if total <= 0 || codec > 3 {
		return errLayout
	}
	return streamInfo(r, magic+" "+[...]string{"PCM8", "PCM16", "DSP ADPCM", "IMA ADPCM"}[codec], rate, ch, total)
}

func readBWAV(r *Record, b []byte) error {
	if len(b) < 92 || le.Uint16(b[4:]) != 0xfeff || le.Uint16(b[16:]) > 2 {
		return errLayout
	}
	ch := int(le.Uint16(b[14:]))
	start := int64(le.Uint32(b[68:]))
	frames := int64(le.Uint32(b[28:]))
	if start < int64(16+76*ch) || start >= r.Size || frames <= 0 {
		return errLayout
	}
	return streamInfo(r, "BWAV", int(le.Uint32(b[20:])), ch, frames)
}
