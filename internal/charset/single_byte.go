package charset

import (
	"sync"
	"unicode/utf8"
)

// Keep mappings immutable and build the reverse map only when a codec is
// actually used. Several pages replace ASCII control positions with letters.
func singleByte(name string) recordCodec {
	table := sync.OnceValue(func() *[256]rune {
		return (*[256]rune)([]rune(pageData[name]))
	})
	reverse := sync.OnceValue(func() map[rune]byte {
		m := make(map[rune]byte, 256)
		for i, r := range table() {
			if _, ok := m[r]; !ok && r != utf8.RuneError {
				m[r] = byte(i)
			}
		}
		return m
	})
	return recordCodec{
		decode: func(src []byte) ([]byte, error) {
			out := make([]byte, 0, len(src))
			chars := table()
			for _, c := range src {
				r := chars[c]
				if r == utf8.RuneError {
					return nil, ErrInvalid
				}
				out = utf8.AppendRune(out, r)
			}
			return out, nil
		},
		encode: func(src []byte) ([]byte, error) {
			m := reverse()
			dst := make([]byte, 0, len(src))
			for len(src) > 0 {
				r, n := utf8.DecodeRune(src)
				c, ok := m[r]
				if !ok {
					return nil, ErrInvalid
				}
				dst = append(dst, c)
				src = src[n:]
			}
			return dst, nil
		},
	}
}
