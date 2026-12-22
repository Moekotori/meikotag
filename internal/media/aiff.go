package media

import (
	"math"
	"strings"
)

// AIFF uses big-endian IFF sizes and a ten-byte extended sample rate.
// Only touch existing native text chunks and the selected ID3 block.
var aiffNames = map[string]string{"NAME": "TITLE", "AUTH": "ARTIST", "ANNO": "COMMENT", "(c) ": "COPYRIGHT"}

func (l *layout) aiff(h []byte) error {
	if len(h) < 12 || (string(h[8:12]) != "AIFF" && string(h[8:12]) != "AIFC") {
		return errLayout
	}
	l.order = be
	l.r.Codec = "PCM"
	l.appendAt = int64(be.Uint32(h[4:])) + 8
	if l.appendAt > l.r.Size || l.appendAt < 12 {
		return errLayout
	}
	var audio, common bool
	native := Tags{}
	pos := int64(12)
	for i := 0; pos < l.appendAt; i++ {
		if i >= 65536 || pos+8 > l.appendAt {
			return errLayout
		}
		head, err := readAt(l.src, pos, 8)
		if err != nil {
			return err
		}
		id := string(head[:4])
		size := int64(be.Uint32(head[4:]))
		next := pos + 8 + size
		if next > l.appendAt {
			return errLayout
		}
		if size%2 != 0 {
			if next < l.appendAt {
				next++
			} else if l.idEnd == 0 && id != "ID3 " && id != "id3 " {
				l.endPad = 1
			}
		}
		switch id {
		case "COMM":
			if size < 18 || common {
				return errLayout
			}
			b, e := readAt(l.src, pos+8, min(size, 22))
			if e != nil {
				return e
			}
			common = true
			r := l.r
			r.Channels = int(be.Uint16(b))
			samples := int64(be.Uint32(b[2:]))
			r.Bits = int(be.Uint16(b[6:]))
			rate := math.Ldexp(float64(be.Uint64(b[10:18])), int(be.Uint16(b[8:]))-16383-63)
			if rate < 1 || rate > 1e8 || r.Channels < 1 {
				return errLayout
			}
			r.Rate = int(math.Round(rate))
			r.Millis = samples * 1000 / int64(r.Rate)
			if string(h[8:12]) == "AIFC" && len(b) == 22 && string(b[18:22]) != "NONE" {
				r.Codec = strings.TrimSpace(string(b[18:22]))
			}
		case "SSND":
			if size < 8 {
				return errLayout
			}
			audio = true
		case "ID3 ", "id3 ":
			if err = l.id3(pos+8, size, pos, next); err != nil {
				return err
			}
		default:
			if key := aiffNames[id]; key != "" && !l.artOnly {
				b, e := readAt(l.src, pos+8, size)
				if e != nil {
					return e
				}
				if value := legacy(b); value != "" {
					native[key] = append(native[key], value)
				}
				if l.full {
					l.aiffText = append(l.aiffText, splice{pos, next, head[:4]})
				}
			}
		}
		pos = next
	}
	if !common || !audio {
		return errLayout
	}
	for k, v := range native {
		if len(l.r.Tags[k]) == 0 {
			l.r.Tags[k] = v
		}
	}
	return nil
}
func (l *layout) aiffSplices(changes Tags) []splice {
	var parts []splice
	seen := map[string]bool{}
	for _, c := range l.aiffText {
		name := string(c.data)
		k := aiffNames[name]
		if v, changed := changes[k]; changed {
			c.data = nil
			if !seen[k] && len(v) > 0 {
				c.data = l.chunk(name, []byte(strings.Join(v, " / ")))
			}
			parts = append(parts, c)
			seen[k] = true
		}
	}
	return parts
}
