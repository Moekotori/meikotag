package media

import (
	"bytes"
	"cmp"
	"math"
	"os"
	"slices"
)

var realKeys = [...]string{"TITLE", "ARTIST", "COPYRIGHT", "COMMENT"}

// Standalone RealAudio uses four 8-bit length-prefixed strings.
// V3 may have an additional codec identifier following the strings.
// V4 instead puts the interleaver and codec before the text.
func raFields(h []byte, size int64) (start, end int64) {
	switch be.Uint16(h[4:]) {
	case 3:
		start, end = 22, 8+int64(be.Uint16(h[6:]))
	case 4:
		if len(h) < 69 || string(h[8:12]) != ".ra4" || be.Uint16(h[16:]) != 4 || h[56] != 4 || h[61] != 4 {
			return 0, 0
		}
		start, end = 69, 16+int64(be.Uint32(h[18:]))
	default:
		return 0, 0
	}
	if end-start < 4 || end >= size || end-start > 65535 {
		return 0, 0
	}
	return start, end
}

func raText(f *os.File, r *Record, h []byte) ([]byte, error) {
	start, end := raFields(h, r.Size)
	if start == 0 {
		return nil, errCompanion
	}
	raw, e := headerAt(f, h, start, end-start)
	if e != nil {
		return nil, e
	}
	b := raw
	var values [4]string
	for i := range values {
		if len(b) < 1 || int(b[0]) >= len(b) {
			return nil, errCompanion
		}
		values[i] = fixedField(b[1 : 1+int(b[0])])
		b = b[1+int(b[0]):]
	}
	if h[5] == 4 && len(b) != 0 {
		return nil, errCompanion
	}
	for i, key := range realKeys {
		r.setDiscTag(key, values[i])
	}
	return raw, nil
}

func raChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, min(69, old.Size))
	if e != nil {
		return nil, e
	}
	raw, e := raText(f, &Record{Summary: old.Summary, Tags: Tags{}}, h)
	if e != nil {
		return nil, e
	}
	next, e := realFields(raw, p, 1)
	if e != nil || len(next)+14 > 65535 {
		return nil, errCompanion
	}
	start, end := raFields(h, old.Size)
	if h[5] == 4 {
		return []splice{{18, 22, be.AppendUint32(nil, uint32(start-16+int64(len(next))))}, {start, end, next}}, nil
	}
	return []splice{{6, 8, be.AppendUint16(nil, 14+uint16(len(next)))}, {start, end, next}}, nil
}

func realFields(body []byte, p Patch, width int) ([]byte, error) {
	var data []byte
	for _, key := range realKeys {
		if len(body) < width {
			return nil, errCompanion
		}
		n := int(body[0])
		if width == 2 {
			n = int(be.Uint16(body))
		}
		if n > len(body)-width {
			return nil, errLayout
		}
		field := body[width : width+n]
		if v, ok := changedValue(p, key); ok {
			field = []byte(v)
		}
		if len(field) >= 1<<(width*8) {
			return nil, errCompanion
		}
		if width == 1 {
			data = append(data, byte(len(field)))
		} else {
			data = be.AppendUint16(data, uint16(len(field)))
		}
		data = append(data, field...)
		body = body[width+n:]
	}
	return append(data, body...), nil
}

// CONT lengths are variable. Moving DATA is safe only for a single DATA
// section without INDX or other absolute offsets. Otherwise retain its offset.
func realChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 18)
	if e != nil {
		return nil, e
	}
	if !bytes.HasPrefix(h, []byte(".RMF")) {
		return raChanges(f, old, p)
	}
	var prop, start, end, offset, index int64
	canMove := true
	var data []byte
	for pos := int64(0); pos < old.Size; {
		h, e := readAt(f, pos, 10)
		if e != nil {
			return nil, e
		}
		n := int64(be.Uint32(h[4:]))
		if n < 10 || be.Uint16(h[8:]) != 0 {
			return nil, errCompanion
		}
		switch string(h[:4]) {
		case ".RMF", "MDPR":
		case "PROP":
			if n != 50 || prop != 0 {
				return nil, errCompanion
			}
			prop = pos
			b, e := readAt(f, pos+38, 8)
			if e != nil {
				return nil, e
			}
			index, offset = int64(be.Uint32(b)), int64(be.Uint32(b[4:]))
		case "CONT":
			if start != 0 || n > 1<<18 {
				return nil, errCompanion
			}
			start, end = pos, pos+n
			raw, e := readAt(f, pos+10, n-10)
			if e != nil {
				return nil, e
			}
			data, e = realFields(raw, p, 2)
			if e != nil {
				return nil, e
			}
		case "DATA":
			if start == 0 || len(data)+10 > 1<<18 {
				return nil, errCompanion
			}
			delta := int64(len(data)) + 10 - (end - start)
			var parts []splice
			if delta != 0 {
				b, e := readAt(f, pos+14, 4)
				if e != nil {
					return nil, e
				}
				if !canMove || prop == 0 || index != 0 || be.Uint32(b) != 0 || offset != pos || pos+delta > math.MaxUint32 {
					if delta > 0 {
						return nil, errCompanion
					}
					data = append(data, make([]byte, -delta)...)
				} else {
					parts = append(parts, splice{prop + 42, prop + 46, be.AppendUint32(nil, uint32(pos+delta))})
				}
			}
			chunk := be.AppendUint32([]byte("CONT"), uint32(10+len(data)))
			parts = append(parts, splice{start, end, append(append(chunk, 0, 0), data...)})
			slices.SortFunc(parts, func(a, b splice) int { return cmp.Compare(a.start, b.start) })
			return parts, nil
		default:
			canMove = false
		}
		pos += n
	}
	return nil, errLayout
}
