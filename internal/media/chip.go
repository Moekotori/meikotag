package media

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

func readChip(f *os.File, r *Record, b []byte) error {
	r.Codec = r.Format
	switch r.Format {
	case "HES":
		if len(b) <= 32 || string(b[:4]) != "HESM" || string(b[16:20]) != "DATA" {
			return errLayout
		}
		if n := int64(le.Uint32(b[20:])); n == 0 || n > r.Size-32 {
			return errLayout
		}
	case "KSS":
		if len(b) <= 16 || string(b[:4]) != "KSCC" && string(b[:4]) != "KSSX" {
			return errLayout
		}
		if n := int64(le.Uint16(b[6:])); n == 0 || 16+int64(b[14])+n > r.Size {
			return errLayout
		}
		r.noEmbedded = true
		if b[14] >= 16 && len(b) >= 32 {
			first, last := le.Uint16(b[24:]), le.Uint16(b[26:])
			if last >= first {
				r.setDiscTag("TRACKTOTAL", strconv.Itoa(int(last-first)+1))
			}
			if _, note, e := kssTitle(f, b, r.Size); e == nil {
				r.noEmbedded = false
				r.setDiscTag("TITLE", fixedField(note))
			} else if e != errCompanion {
				return e
			}
		}
	case "GYM":
		if len(b) <= 428 || string(b[:4]) != "GYMX" {
			return errLayout
		}
		r.setDiscTag("TITLE", fixedField(b[4:36]))
		r.setDiscTag("ALBUM", fixedField(b[36:68]))
		r.setDiscTag("COPYRIGHT", fixedField(b[68:100]))
		r.setDiscTag("COMMENT", fixedField(b[164:420]))
	case "AY":
		if len(b) < 24 || string(b[:8]) != "ZXAYEMUL" || b[17] > b[16] {
			return errLayout
		}
		relative := func(at int) int64 { return int64(at) + int64(int16(be.Uint16(b[at:]))) }
		tracks := int(b[16]) + 1
		if start := relative(18); start < 20 || start+int64(4*tracks) > r.Size {
			return errLayout
		}
		for i, key := range []string{"ARTIST", "COMMENT"} {
			offset := relative(12 + 2*i)
			if offset < 20 || offset >= r.Size {
				continue
			}
			p, e := headerAt(f, b, offset, min(1024, r.Size-offset))
			if e != nil {
				return e
			}
			r.setDiscTag(key, fixedField(p))
		}
		r.setDiscTag("TRACKTOTAL", strconv.Itoa(tracks))
	case "SAP":
		return readSAP(r, b)
	default:
		return errLayout
	}
	return nil
}

func readSAP(r *Record, b []byte) error {
	start := bytes.Index(b, []byte{255, 255})
	if start < 10 || start+6 > len(b) || !bytes.HasPrefix(b, []byte("SAP\r\n")) {
		return errLayout
	}
	size := int(le.Uint16(b[start+4:])) - int(le.Uint16(b[start+2:])) + 1
	if size <= 0 || int64(start+6+size) > r.Size {
		return errLayout
	}
	valid := false
	tracks := 1
	for line := range bytes.SplitSeq(b[5:start], []byte{'\n'}) {
		k, v, ok := bytes.Cut(bytes.TrimSpace(line), []byte{' '})
		if !ok {
			continue
		}
		value := strings.Trim(fixedField(v), "\"")
		switch string(k) {
		case "TYPE":
			valid = len(value) == 1 && strings.Contains("BCDS", value)
		case "AUTHOR":
			r.setDiscTag("ARTIST", value)
		case "NAME":
			r.setDiscTag("TITLE", value)
		case "DATE":
			r.setDiscTag("DATE", value)
		case "SONGS":
			tracks, _ = strconv.Atoi(value)
		case "TIME":
			if r.Millis == 0 {
				time, _, _ := strings.Cut(value, " ")
				r.Millis = gameTime(time)
			}
		}
	}
	if !valid || tracks < 1 || tracks > 256 {
		return errLayout
	}
	if tracks > 1 {
		r.Millis = 0
	}
	r.setDiscTag("TRACKTOTAL", strconv.Itoa(tracks))
	return nil
}
