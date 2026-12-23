package charset

import (
	"unicode/utf8"
)

// The two unusual UCS-4 octet orders defined in XML Appendix F.
func unusualOrder(order [4]int) recordCodec {
	return recordCodec{
		func(b []byte) ([]byte, error) {
			if len(b)%4 != 0 {
				return nil, ErrInvalid
			}
			out := make([]byte, 0, len(b)/2)
			for len(b) > 0 {
				r := rune(b[order[0]])<<24 | rune(b[order[1]])<<16 | rune(b[order[2]])<<8 | rune(b[order[3]])
				if !utf8.ValidRune(r) {
					return nil, ErrInvalid
				}
				out = utf8.AppendRune(out, r)
				b = b[4:]
			}
			return out, nil
		},
		func(b []byte) ([]byte, error) {
			if !utf8.Valid(b) {
				return nil, ErrInvalid
			}
			out := make([]byte, 0, 4*utf8.RuneCount(b))
			for len(b) > 0 {
				r, n := utf8.DecodeRune(b)
				var p [4]byte
				for i, j := range order {
					p[j] = byte(r >> (24 - 8*i))
				}
				out = append(out, p[:]...)
				b = b[n:]
			}
			return out, nil
		},
	}
}
