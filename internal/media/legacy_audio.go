package media

import (
	"os"
)

// These self-describing legacy streams have no shared writable metadata
// layout. Keep the declared PCM properties separate from the file size.
func readLegacyAudio(f *os.File, r *Record, b []byte) error {
	if len(b) <= 16 {
		return errLayout
	}
	var units int64
	var rate, ch int
	switch r.Format {
	case "OFR", "OFS":
		if len(b) < 76 || string(b[:4]) != "OFR " {
			return errLayout
		}
		if n := le.Uint32(b[4:]); n != 12 && n < 15 || int64(n)+8 >= r.Size {
			return errLayout
		}
		units = int64(le.Uint32(b[8:])) | int64(le.Uint16(b[12:]))<<32
		if b[14] < 8 {
			r.Bits = (int(b[14])/2 + 1) * 8
		}
		ch, rate, r.Codec = int(b[15])+1, int(le.Uint32(b[16:])), "OptimFROG"
	case "LA":
		if len(b) <= 49 || string(b[:3]) != "LA0" || b[3] < '0' || b[3] > '9' ||
			string(b[8:12]) != "WAVE" || string(b[16:20]) != "fmt " || le.Uint32(b[20:]) != 16 || le.Uint16(b[24:]) != 1 {
			return errLayout
		}
		ch, rate, r.Codec = int(le.Uint16(b[26:])), int(le.Uint32(b[28:])), "La"
		r.Bits = int(le.Uint16(b[38:]))
		header := int64(le.Uint32(b[12:]))
		if header == 0 || string(b[:4]) != "LA04" {
			r.noEmbedded = true
			units = int64(le.Uint32(b[40:]))
		} else {
			l := layout{r: r, src: f, kind: "RIFF", order: le, full: r.fullRead, appendAt: header + 16}
			var e error
			units, _, e = l.laHeader(b)
			if e != nil {
				return e
			}
		}
		if r.Bits < 8 || r.Bits > 32 || r.Bits%8 != 0 || int(le.Uint16(b[36:])) != ch*r.Bits/8 {
			return errLayout
		}
	case "RKA", "RK":
		if string(b[:4]) != "RKA7" || b[12] > 2 || (b[13] != 8 && b[13] != 16) || b[15]&2 == 0 {
			return errLayout
		}
		r.Bits = int(b[13])
		ch, rate, r.Codec = int(b[12]), int(le.Uint32(b[8:])), "RKA"
		units = int64(le.Uint32(b[4:])) * 8 / int64(r.Bits)
	case "BONK":
		_, at, _, e := bonkHeader(f, r, b, false)
		if e != nil {
			return e
		}
		p, e := headerAt(f, b, at, 22)
		if e != nil {
			return e
		}
		if order := le.Uint16(p[17:]); order == 0 || order > 2048 || p[19] == 0 || le.Uint16(p[20:]) == 0 {
			return errLayout
		}
		ch, rate, r.Codec = int(p[14]), int(le.Uint32(p[10:])), "Bonk"
		units = int64(le.Uint32(p[6:]))
	case "ACM":
		if be.Uint32(b) != 0x97280301 || le.Uint16(b[12:])>>4 == 0 {
			return errLayout
		}
		units, ch = int64(le.Uint32(b[4:])), int(le.Uint16(b[8:]))
		rate, r.Codec = int(le.Uint16(b[10:])), "Interplay ACM"
	default:
		return errLayout
	}
	if ch <= 0 || units < int64(ch) {
		return errLayout
	}
	return streamInfo(r, r.Codec, rate, ch, units/int64(ch))
}

// Shorten starts with Rice-coded fields. Limit work to the leading 64
// bytes even for an unterminated unary prefix. Do not assume a CD rate.
func readShorten(_ *os.File, r *Record, b []byte) error {
	if len(b) < 12 || string(b[:4]) != "ajkg" || b[4] > 3 {
		return errLayout
	}
	pos, limit := 40, 8*min(len(b), 64)
	rice := func(k int) int {
		if k < 0 || k > 31 {
			return -1
		}
		next := func() int {
			p := pos
			pos++
			return int(b[p/8] >> (7 - p%8) & 1)
		}
		start := pos
		for pos < limit && next() == 0 {
		}
		if pos+k >= limit {
			return -1
		}
		value := int64(pos - start - 1)
		for range k {
			value = value*2 + int64(next())
		}
		if value > 65535 {
			return -1
		}
		return int(value)
	}
	value := func(width int) int {
		if b[4] > 0 {
			width = rice(2)
		}
		return rice(width)
	}
	kind, ch := value(4), value(0)
	if (kind != 2 && kind != 3 && kind != 5) || ch < 1 || ch > 8 || b[4] > 0 && value(0) <= 0 {
		return errLayout
	}
	r.Codec, r.Channels, r.Bits = "Shorten", ch, 16
	if kind == 2 {
		r.Bits = 8
	}
	return nil
}
