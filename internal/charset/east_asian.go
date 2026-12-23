package charset

import (
	"bytes"
	"unicode/utf8"

	"golang.org/x/text/encoding"
)

// A file may switch character sets within one line. Look for extended
// designations before the shared GB 2312 and JIS X 0208 subsets.
func escapeEncoding(b []byte) string {
	has := func(s string) bool { return bytes.Contains(b, []byte(s)) }
	switch {
	case has("\x1b$)G"), has("\x1b$*H"), has("\x1b$)E"), has("\x1b$+"):
		return "ISO-2022-CN-EXT"
	case has("\x1b$)C"):
		return "ISO-2022-KR"
	case has("\x1b$)A"):
		return "ISO-2022-CN"
	case has("\x1b$A"), has("\x1b$(C"), has("\x1b.A"), has("\x1b.F"):
		return "ISO-2022-JP-2"
	case has("\x1b$(D"):
		return "ISO-2022-JP-1"
	case has("\x1b$B"), has("\x1b$@"), has("\x1b(I"):
		return "ISO-2022-JP"
	}
	return ""
}

// ISO-2022-KR (RFC 1557) and the GB 2312 designation of ISO-2022-CN
// (RFC 1922). Never reinterpret a different CNS plane as GB 2312.
func designatedCodec(id byte, base encoding.Encoding) recordCodec {
	mark := []byte{0x1b, '$', ')', id}
	decode := func(b []byte) ([]byte, error) {
		out := make([]byte, 0, len(b))
		selected, shift := false, false
		for len(b) > 0 {
			switch c := b[0]; c {
			case 0x1b:
				if shift || !bytes.HasPrefix(b, mark) {
					return nil, ErrInvalid
				}
				selected = true
				b = b[4:]
			case 0xe:
				if !selected || shift {
					return nil, ErrInvalid
				}
				shift = true
				b = b[1:]
			case 0xf:
				if !shift {
					return nil, ErrInvalid
				}
				shift = false
				b = b[1:]
			default:
				if shift {
					if len(b) < 2 || c < 33 || c > 126 || b[1] < 33 || b[1] > 126 {
						return nil, ErrInvalid
					}
					out = append(out, c|128, b[1]|128)
					b = b[2:]
				} else {
					if c >= 128 {
						return nil, ErrInvalid
					}
					out = append(out, c)
					b = b[1:]
				}
			}
		}
		if shift {
			return nil, ErrInvalid
		}
		return base.NewDecoder().Bytes(out)
	}
	encode := func(src []byte) ([]byte, error) {
		b, err := base.NewEncoder().Bytes(src)
		if err != nil {
			return nil, err
		}
		out := make([]byte, 0, len(b))
		selected, shift := false, false
		for len(b) > 0 {
			if b[0] < 128 {
				if b[0] == 0x1b || b[0] == 14 || b[0] == 15 {
					return nil, ErrInvalid
				}
				if shift {
					out = append(out, 15)
					shift = false
				}
				if b[0] == '\n' && id == 'A' {
					selected = false
				}
				out = append(out, b[0])
				b = b[1:]
				continue
			}
			if len(b) < 2 || b[0] < 0xa1 || b[0] > 0xfe || b[1] < 0xa1 || b[1] > 0xfe {
				return nil, ErrInvalid
			}
			if !selected {
				out = append(out, mark...)
				selected = true
			}
			if !shift {
				out = append(out, 14)
				shift = true
			}
			out = append(out, b[0]&127, b[1]&127)
			b = b[2:]
		}
		if shift {
			out = append(out, 15)
		}
		return out, nil
	}
	return recordCodec{decode, encode}
}

func thaiCodec(iso bool) recordCodec {
	codePoint := func(v byte) rune {
		switch {
		case v < 128 || iso && v <= 160:
			return rune(v)
		case v >= 0xa1 && v <= 0xda || v >= 0xdf && v <= 0xfb:
			return 0xe00 + rune(v) - 160
		}
		return -1
	}
	return recordCodec{
		func(b []byte) ([]byte, error) {
			out := make([]byte, 0, len(b))
			for _, c := range b {
				r := codePoint(c)
				if r < 0 {
					return nil, ErrInvalid
				}
				out = utf8.AppendRune(out, r)
			}
			return out, nil
		},
		func(b []byte) ([]byte, error) {
			out := make([]byte, 0, len(b))
			for len(b) > 0 {
				r, n := utf8.DecodeRune(b)
				c := byte(r)
				if r >= 0xe01 {
					c = byte(r - 0xe00 + 160)
				}
				if codePoint(c) != r {
					return nil, ErrInvalid
				}
				out = append(out, c)
				b = b[n:]
			}
			return out, nil
		},
	}
}
