package media

import "os"

// OctaMED keeps the title in an optional extension with absolute pointers.
func readMED(f *os.File, r *Record, b []byte) error {
	if len(b) < 52 || string(b[:3]) != "MMD" || b[3] < '0' || b[3] > '3' {
		return errLayout
	}
	end := int64(be.Uint32(b[4:]))
	song, blocks, exp := int64(be.Uint32(b[8:])), int64(be.Uint32(b[16:])), int64(be.Uint32(b[32:]))
	if end > r.Size || song < 52 || song+508 > end || blocks < 52 || blocks+4 > end {
		return errLayout
	}
	r.Codec = string(b[:4])
	if exp == 0 {
		return nil
	}
	if exp < 52 || exp+52 > end {
		return errLayout
	}
	h, e := headerAt(f, b, exp+44, 8)
	if e != nil {
		return e
	}
	offset, size := int64(be.Uint32(h)), int64(be.Uint32(h[4:]))
	if size == 0 {
		return nil
	}
	if offset < 52 || offset+size > end || size > 65536 {
		return errLayout
	}
	name, e := headerAt(f, b, offset, size)
	if e != nil {
		return e
	}
	r.setDiscTag("TITLE", fixedField(name))
	return nil
}

// The new MASI layout uses little-endian chunk lengths without IFF padding.
func readPSM(f *os.File, r *Record, b []byte) error {
	if len(b) < 32 || string(b[:4]) != "PSM " || string(b[8:12]) != "FILE" {
		return errLayout
	}
	size := int64(le.Uint32(b[4:]))
	if size+12 != r.Size && size+8 != r.Size {
		return errLayout
	}
	r.Codec = "PSM"
	at := int64(12)
	for range 256 {
		if at+8 > r.Size {
			return errLayout
		}
		h, e := headerAt(f, b, at, 8)
		if e != nil {
			return e
		}
		n := int64(le.Uint32(h[4:]))
		at += 8
		if n > r.Size-at {
			return errLayout
		}
		switch string(h[:4]) {
		case "TITL":
			if n > 0 && n <= 4096 {
				p, e := headerAt(f, b, at, n)
				if e != nil {
					return e
				}
				r.setDiscTag("TITLE", fixedField(p))
			}
		case "SONG":
			if n < 11 {
				return errLayout
			}
			return nil
		}
		at += n
	}
	return errLayout
}
