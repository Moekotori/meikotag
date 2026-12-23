package media

import (
	"bytes"
	"os"
)

func realParameters(r *Record, p []byte) error {
	if len(p) < 8 || string(p[:4]) != ".ra\xfd" {
		return errLayout
	}
	switch be.Uint16(p[4:]) {
	case 3:
		if len(p) < 22 || be.Uint16(p[6:]) < 14 {
			return errLayout
		}
		r.Rate, r.Channels = 8000, 1
	case 4, 5:
		at := 48
		if p[5] == 5 {
			at += 6
		}
		if len(p) < at+8 || string(p[8:11]) != ".ra" {
			return errLayout
		}
		r.Rate = int(be.Uint16(p[at:]))
		r.Channels = int(be.Uint16(p[at+6:]))
		if r.Rate == 0 || r.Channels < 1 || r.Channels > 32 {
			return errLayout
		}
	default:
		return errLayout
	}
	r.Codec = "RealAudio"
	return nil
}

// The MDPR MIME and codec data must both identify a local audio stream.
// Never follow RAM/RPM redirectors or use arbitrary container text as a URL.
func readReal(f *os.File, r *Record, b []byte) error {
	if len(b) < 18 {
		return errLayout
	}
	if string(b[:4]) == ".ra\xfd" {
		if e := realParameters(r, b); e != nil {
			return e
		}
		if b[5] == 3 {
			if int64(be.Uint16(b[6:]))+8 >= r.Size {
				return errLayout
			}
		} else if n := int64(be.Uint32(b[18:])); n < 36 || n+16 >= r.Size {
			return errLayout
		}
		if _, e := raText(f, r, b); e == errCompanion {
			r.noEmbedded = true
		} else if e != nil {
			return e
		}
		return nil
	}
	if string(b[:4]) != ".RMF" {
		return errLayout
	}
	var pos int64
	found, fixed144 := false, false
	streams := 0
	for range 256 {
		if pos > r.Size-10 {
			return errLayout
		}
		h, e := headerAt(f, b, pos, 10)
		if e != nil {
			return e
		}
		n := int64(be.Uint32(h[4:]))
		if n < 10 {
			return errLayout
		}
		if string(h[:4]) == "DATA" {
			// Some encoders include ten extra bytes in this chunk length.
			if !found || n <= 18 || n > r.Size-pos+10 || pos+30 >= r.Size {
				return errLayout
			}
			p, e := headerAt(f, b, pos+18, 4)
			if e != nil || be.Uint16(p[2:]) < 12 || int64(be.Uint16(p[2:])) > r.Size-pos-18 {
				return errLayout
			}
			// Some RealAudio 14.4 encoders leave duration at zero.
			// Only infer it for a single stream with whole 20 ms frames.
			if r.Millis == 0 && fixed144 && streams == 1 && be.Uint16(p[2:]) == 32 {
				count, e := headerAt(f, b, pos+10, 4)
				if e != nil {
					return e
				}
				packets := int64(be.Uint32(count))
				if packets*32 <= r.Size-pos-18 {
					r.Millis = packets * 20
				}
			}
			return nil
		}
		if n > r.Size-pos {
			return errLayout
		}
		switch string(h[:4]) {
		case "CONT":
			if n > 1<<18 {
				return errLayout
			}
			body, e := headerAt(f, b, pos+10, n-10)
			if e != nil {
				return e
			}
			for _, key := range []string{"TITLE", "ARTIST", "COPYRIGHT", "COMMENT"} {
				if len(body) < 2 {
					return errLayout
				}
				size := int(be.Uint16(body))
				if size+2 > len(body) {
					return errLayout
				}
				r.setDiscTag(key, fixedField(body[2:2+size]))
				body = body[2+size:]
			}
		case "MDPR":
			streams++
			if found {
				break
			}
			if n < 46 || n > 1<<18 {
				return errLayout
			}
			p, e := headerAt(f, b, pos, n)
			if e != nil {
				return e
			}
			i := 41 + int(p[40])
			if i >= len(p) {
				return errLayout
			}
			end := i + 1 + int(p[i])
			if end+4 > len(p) {
				return errLayout
			}
			if !bytes.HasPrefix(p[i+1:end], []byte("audio/")) {
				break
			}
			size := int(be.Uint32(p[end:]))
			if size > len(p)-end-4 {
				return errLayout
			}
			if e := realParameters(r, p[end+4:end+4+size]); e != nil {
				break
			}
			fixed144 = bytes.Contains(p[end+4:end+4+size], []byte("\x04lpcJ"))
			r.Millis = int64(be.Uint32(p[36:]))
			r.Kbps = int(be.Uint32(p[16:])) / 1000
			found = true
		}
		pos += n
	}
	return errLayout
}
