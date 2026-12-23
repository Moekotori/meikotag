package charset

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
	"unicode/utf8"
)

// UTF-7 (RFC 2152) and the modified IMAP spelling (RFC 3501 §5.1.3).
// Only a signature or an explicit selection enables this ASCII-compatible
// decoder. A plus sign in a normal title must remain a plus sign.
func shiftedCodec(imap bool) recordCodec {
	marker, last := byte('+'), byte('/')
	if imap {
		marker, last = '&', ','
	}
	alphabet := base64.NewEncoding("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+" + string(last)).WithPadding(base64.NoPadding).Strict()
	direct := func(b byte) bool {
		if imap {
			return b >= 32 && b <= 126
		}
		return b == '\r' || b == '\n' || b == '\t' || b >= 32 && b <= 125 && b != '\\'
	}
	is64 := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '+' || b == last
	}
	decode := func(b []byte) ([]byte, error) {
		out := make([]byte, 0, len(b))
		var raw []byte
		for len(b) > 0 {
			if b[0] != marker {
				if !direct(b[0]) {
					return nil, ErrInvalid
				}
				out = append(out, b[0])
				b = b[1:]
				continue
			}
			b = b[1:]
			if len(b) > 0 && b[0] == '-' {
				out = append(out, marker)
				b = b[1:]
				continue
			}
			i := 0
			for i < len(b) && is64(b[i]) {
				i++
			}
			if i == 0 || imap && (i == len(b) || b[i] != '-') {
				return nil, ErrInvalid
			}
			var err error
			raw, err = alphabet.AppendDecode(raw[:0], b[:i])
			if err != nil || len(raw)%2 != 0 {
				return nil, ErrInvalid
			}
			for pos := 0; pos < len(raw); pos += 2 {
				r := rune(binary.BigEndian.Uint16(raw[pos:]))
				if utf16.IsSurrogate(r) {
					pos += 2
					if pos >= len(raw) {
						return nil, ErrInvalid
					}
					r = utf16.DecodeRune(r, rune(binary.BigEndian.Uint16(raw[pos:])))
					if r == utf8.RuneError {
						return nil, ErrInvalid
					}
				}
				if imap && r >= 32 && r <= 126 {
					return nil, ErrInvalid
				}
				out = utf8.AppendRune(out, r)
			}
			b = b[i:]
			if len(b) > 0 && b[0] == '-' {
				b = b[1:]
			}
		}
		return out, nil
	}
	encode := func(b []byte) ([]byte, error) {
		if !utf8.Valid(b) {
			return nil, ErrInvalid
		}
		out := make([]byte, 0, len(b))
		var run []byte
		for len(b) > 0 {
			if direct(b[0]) {
				out = append(out, b[0])
				if b[0] == marker {
					out = append(out, '-')
				}
				b = b[1:]
				continue
			}
			run = run[:0]
			for len(b) > 0 && !direct(b[0]) {
				r, n := utf8.DecodeRune(b)
				b = b[n:]
				if r > 0xffff {
					hi, lo := utf16.EncodeRune(r)
					run = binary.BigEndian.AppendUint16(run, uint16(hi))
					r = lo
				}
				run = binary.BigEndian.AppendUint16(run, uint16(r))
			}
			out = alphabet.AppendEncode(append(out, marker), run)
			out = append(out, '-')
		}
		return out, nil
	}
	return recordCodec{decode, encode}
}

// UTF-7 may encode a BOM and the first non-ASCII character in the same
// shifted run. In that case leave it to the decoder and strip U+FEFF later.
func shiftedSignature(b []byte) bool {
	return len(b) >= 4 && bytes.Equal(b[:3], []byte("+/v")) && bytes.IndexByte([]byte("89+/"), b[3]) >= 0
}
