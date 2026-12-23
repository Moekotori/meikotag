package media

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// Module channels are pattern columns, not rendered speaker channels.
// Preserve the original tempo hint but don't invent a PCM format or time
// for songs whose pattern jumps, speed changes and loops need a renderer.
func readModule(f *os.File, r *Record, b []byte) error {
	r.Codec = r.Format
	var title []byte
	tempo := 0
	u16 := func(offset int) int { return int(le.Uint16(b[offset:])) }
	switch r.Format {
	case "MOD", "NST", "WOW":
		if len(b) < 1084 || b[950] == 0 || b[950] > 128 {
			return errLayout
		}
		channels := modChannels(string(b[1080:1084]))
		if r.Format == "WOW" && string(b[1080:1084]) == "M.K." {
			channels = 8
		}
		if channels == 0 {
			return errLayout
		}
		patterns := 0
		for _, n := range b[952 : 952+int(b[950])] {
			if n >= 128 {
				return errLayout
			}
			patterns = max(patterns, int(n)+1)
		}
		need := 1084 + patterns*64*4*channels
		for i := range 31 {
			s := b[20+30*i:]
			if s[25] > 64 {
				return errLayout
			}
			need += 2 * int(be.Uint16(s[22:]))
		}
		if int64(need) > r.Size {
			return errLayout
		}
		title = b[:20]
	case "XM":
		if len(b) < 80 || string(b[:17]) != "Extended Module: " || b[37] != 0x1a || u16(58) < 0x102 || u16(58) > 0x104 {
			return errLayout
		}
		start := int64(le.Uint32(b[60:])) + 60
		if u16(64) < 1 || u16(64) > 256 || u16(68) < 1 || u16(68) > 128 || u16(70) > 256 || start < int64(80+u16(64)) || start+int64(8*u16(70)+4*u16(72)) > r.Size {
			return errLayout
		}
		title, tempo = b[17:37], u16(78)
		r.setDiscTag("ENCODING", fixedField(b[38:58]))
	case "S3M":
		if len(b) < 96 || b[28] != 0x1a || b[29] != 0x10 || string(b[44:48]) != "SCRM" || u16(32) < 1 || u16(32) > 256 || u16(36) > 256 {
			return errLayout
		}
		if int64(96+u16(32)+2*(u16(34)+u16(36))) > r.Size {
			return errLayout
		}
		title, tempo = b[:28], int(b[50])
	case "IT", "MPTM":
		if len(b) < 192 || string(b[:4]) != "IMPM" || u16(32) < 1 || int64(192+u16(32)+4*(u16(34)+u16(36)+u16(38))) > r.Size {
			return errLayout
		}
		title, tempo = b[4:30], int(b[51])
		if u16(46)&1 != 0 && u16(54) > 0 {
			at, n := int64(le.Uint32(b[56:])), int64(u16(54))
			if at < 192 || at+n > r.Size {
				return errLayout
			}
			message, err := headerAt(f, b, at, n)
			if err != nil {
				return err
			}
			r.setDiscTag("COMMENT", fixedField(message))
		}
	case "MTM":
		if len(b) < 66 || string(b[:3]) != "MTM" || b[3] >= 0x20 || b[27] > 127 || b[33] < 1 || b[33] > 32 {
			return errLayout
		}
		need := 66 + 37*int(b[30]) + 128 + 192*u16(24) + 64*(int(b[26])+1) + u16(28)
		if int64(need) > r.Size {
			return errLayout
		}
		title = b[4:24]
	default:
		return errLayout
	}
	r.setDiscTag("TITLE", fixedField(title))
	if tempo >= 32 && tempo <= 512 {
		r.setDiscTag("BPM", strconv.Itoa(tempo))
	}
	return nil
}

func fixedField(b []byte) string {
	if wideBOM(b) {
		if value, ok := fixedUnicode(b); ok {
			return strings.TrimSpace(value)
		}
	}
	text, _, _ := bytes.Cut(b, []byte{0})
	return strings.TrimSpace(legacy(text))
}

func modChannels(id string) int {
	switch id {
	case "M.K.", "M!K!", "M&K!", "N.T.", "FLT4":
		return 4
	case "OKTA", "OCTA", "CD81":
		return 8
	}
	digits, ok := strings.CutSuffix(id, "CHN")
	if !ok {
		digits, ok = strings.CutSuffix(id, "CH")
	}
	if !ok {
		return 0
	}
	n, e := strconv.Atoi(digits)
	if e != nil || n < 1 || n > 64 {
		return 0
	}
	return n
}
