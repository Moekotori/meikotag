package media

import (
	"bytes"
	"os"
	"strconv"
)

// One file remains one record. The number of selectable songs in a sound
// program is not the number of speaker channels or an estimated duration.
func readGameMusic(_ *os.File, r *Record, b []byte) error {
	var count, at int
	r.Codec = r.Format
	switch r.Format {
	case "NSF":
		if len(b) <= 128 || string(b[:5]) != "NESM\x1a" || b[5] < 1 || b[5] > 2 || b[7] < 1 || b[7] > b[6] {
			return errLayout
		}
		count, at = int(b[6]), 14
	case "GBS":
		if len(b) <= 112 || string(b[:4]) != "GBS\x01" || b[5] < 1 || b[5] > b[4] {
			return errLayout
		}
		count, at = int(b[4]), 16
	case "SID":
		if len(b) < 118 || string(b[:4]) != "PSID" && string(b[:4]) != "RSID" {
			return errLayout
		}
		version, offset := be.Uint16(b[4:]), be.Uint16(b[6:])
		if version < 1 || version > 4 || version == 1 && (offset != 118 || b[0] == 'R') || version >= 2 && offset != 124 || int64(offset) >= r.Size {
			return errLayout
		}
		count, at = int(be.Uint16(b[14:])), 22
		r.Codec = string(b[:4])
	case "SPC":
		if len(b) < 256 || r.Size < 0x10180 || !bytes.HasPrefix(b, []byte("SNES-SPC700 Sound File Data v0.")) || b[33] != 0x1a || b[34] != 0x1a {
			return errLayout
		}
		r.Rate, r.Channels = 32000, 2
		if b[35] == 0x1a {
			r.setDiscTag("TITLE", fixedField(b[46:78]))
			r.setDiscTag("ALBUM", fixedField(b[78:110]))
			r.setDiscTag("COMMENT", fixedField(b[126:158]))
			// ID666 has distinct text and binary layouts for time and author.
			author := 176
			if secs, e := strconv.ParseUint(fixedField(b[169:172]), 10, 16); e == nil || b[176] >= '0' && b[176] <= '9' {
				author = 177
				fade, _ := strconv.ParseUint(fixedField(b[172:177]), 10, 32)
				if secs > 0 {
					r.Millis = int64(secs*1000 + fade)
				}
			} else if seconds := int64(le.Uint32(b[169:]) & 0xffffff); seconds > 0 && seconds < 86400 {
				r.Millis = seconds*1000 + int64(le.Uint32(b[172:]))
			}
			r.setDiscTag("ARTIST", fixedField(b[author:author+32]))
		}
		return nil
	default:
		return errLayout
	}
	if count < 1 || count > 256 {
		return errLayout
	}
	r.setDiscTag("TRACKTOTAL", strconv.Itoa(count))
	r.setDiscTag("TITLE", fixedField(b[at:at+32]))
	r.setDiscTag("ARTIST", fixedField(b[at+32:at+64]))
	r.setDiscTag("COPYRIGHT", fixedField(b[at+64:at+96]))
	return nil
}

// The extended NSF container stores author strings separately from DATA.
// Skip the sound program by offset. Never execute it or follow references.
func readNSFE(f *os.File, r *Record, head []byte) error {
	if !bytes.HasPrefix(head, []byte("NSFE")) {
		return errLayout
	}
	r.Codec = "NSFE"
	var info, data bool
	at := int64(4)
	for range 512 {
		if at+8 > r.Size {
			return errLayout
		}
		h, e := headerAt(f, head, at, 8)
		if e != nil {
			return e
		}
		n := int64(le.Uint32(h))
		at += 8
		if n > r.Size-at {
			return errLayout
		}
		switch string(h[4:]) {
		case "INFO":
			if info || n < 8 {
				return errLayout
			}
			b, e := headerAt(f, head, at, min(n, 10))
			if e != nil {
				return e
			}
			count := 1
			if n >= 9 {
				count = int(b[8])
			}
			if count < 1 || n >= 10 && int(b[9]) >= count {
				return errLayout
			}
			r.setDiscTag("TRACKTOTAL", strconv.Itoa(count))
			info = true
		case "auth":
			if n > 65536 {
				return errLayout
			}
			fields, e := headerAt(f, head, at, n)
			if e != nil {
				return e
			}
			for _, k := range []string{"TITLE", "ARTIST", "COPYRIGHT", "ENCODEDBY"} {
				var field []byte
				field, fields, _ = bytes.Cut(fields, []byte{0})
				r.setDiscTag(k, fixedField(field))
			}
		case "DATA":
			if !info || data || n == 0 {
				return errLayout
			}
			data = true
		case "NEND":
			if !data || n != 0 || at != r.Size {
				return errLayout
			}
			return nil
		}
		at += n
	}
	return errLayout
}
