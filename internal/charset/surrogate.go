package charset

import (
	"unicode/utf16"
	"unicode/utf8"
)

// CESU-8 and Java's modified UTF-8 represent supplementary characters as
// two three-byte surrogate encodings. Accept only matched pairs, never an
// overlong form or an unpaired half. Java additionally encodes zero as C0 80.
func surrogateCodec(java bool) recordCodec {
	return recordCodec{
		func(b []byte) ([]byte, error) { return fromSurrogates(b, java) },
		func(b []byte) ([]byte, error) {
			if !utf8.Valid(b) {
				return nil, ErrInvalid
			}
			out := make([]byte, 0, len(b))
			for len(b) > 0 {
				r, n := utf8.DecodeRune(b)
				switch {
				case java && r == 0:
					out = append(out, 0xc0, 0x80)
				case n == 4:
					hi, lo := utf16.EncodeRune(r)
					for _, v := range [2]rune{hi, lo} {
						out = append(out, 0xed, 0x80|byte(v>>6&63), 0x80|byte(v&63))
					}
				default:
					out = append(out, b[:n]...)
				}
				b = b[n:]
			}
			return out, nil
		},
	}
}

func surrogatePair(b []byte) bool {
	return len(b) >= 6 && b[0] == 0xed && b[1]&0xf0 == 0xa0 && b[2]&0xc0 == 0x80 &&
		b[3] == 0xed && b[4]&0xf0 == 0xb0 && b[5]&0xc0 == 0x80
}

func fromSurrogates(b []byte, java bool) ([]byte, error) {
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		switch {
		case surrogatePair(b):
			hi := 0xd800 + rune(b[1]&15)<<6 + rune(b[2]&63)
			lo := 0xdc00 + rune(b[4]&15)<<6 + rune(b[5]&63)
			out = utf8.AppendRune(out, utf16.DecodeRune(hi, lo))
			b = b[6:]
		case java && len(b) > 1 && b[0] == 0xc0 && b[1] == 0x80:
			out = append(out, 0)
			b = b[2:]
		default:
			r, n := utf8.DecodeRune(b)
			if n == 4 || r == utf8.RuneError && n == 1 || java && r == 0 {
				return nil, ErrInvalid
			}
			out = append(out, b[:n]...)
			b = b[n:]
		}
	}
	return out, nil
}

func looksLikeCESU(b []byte) bool {
	pair := false
	for len(b) > 0 {
		if surrogatePair(b) {
			pair = true
			b = b[6:]
			continue
		}
		r, n := utf8.DecodeRune(b)
		if n == 4 || r == utf8.RuneError && n == 1 {
			return false
		}
		b = b[n:]
	}
	return pair
}
