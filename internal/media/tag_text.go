package media

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"meikotag/internal/charset"
)

// Some writers put the UTF-16 BOM on the description only. Inherit that
// order for the rest of the same frame. A later BOM still takes precedence.
func frameOrder(enc byte, b []byte) byte {
	if enc == 1 && bytes.HasPrefix(b, []byte("\xfe\xff")) {
		return 2
	}
	return enc
}

// Each value may start with its own BOM. Without a marker inherit the
// preceding segment's byte order, including a TXXX description.
func decodeValues(enc byte, b []byte) []string {
	if enc != 1 && enc != 2 {
		return strings.Split(decodeText(enc, b), "\x00")
	}
	for len(b) >= 2 && b[len(b)-1] == 0 && b[len(b)-2] == 0 {
		b = b[:len(b)-2]
	}
	var out []string
	for {
		if len(b) >= 2 {
			switch be.Uint16(b) {
			case 0xfeff:
				enc = 2
			case 0xfffe:
				enc = 1
			}
		}
		v, rest := splitText(enc, b)
		out = append(out, v)
		if len(rest) == 0 {
			return out
		}
		b = rest
	}
}

func fastText(b []byte) bool {
	return utf8.Valid(b) && !bytes.HasPrefix(b, []byte("+/v")) && bytes.IndexByte(b, 0x1b) < 0 && !bytes.Contains(b, []byte("~{"))
}

// ID3v2.4 uses embedded NULs between values. Detect each byte string
// separately and leave the original frame intact on unrelated edits.
func id3Bytes(enc byte, b []byte) string {
	// A few taggers set the Latin-1/UTF-8 flag even for BOM-prefixed
	// wide strings. Check that evidence before splitting on single NULs.
	if wideBOM(b) {
		if v, ok := fixedUnicode(b); ok {
			return v
		}
	}
	b = bytes.TrimRight(b, "\x00")
	if fastText(b) {
		return string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	}
	if bytes.IndexByte(b, 0) < 0 {
		return oldText(b, enc == 0)
	}
	var out strings.Builder
	for {
		part, rest, ok := bytes.Cut(b, []byte{0})
		out.WriteString(oldText(part, enc == 0))
		if !ok {
			break
		}
		out.WriteByte(0)
		b = rest
	}
	return out.String()
}

func wideBOM(b []byte) bool {
	return len(b) >= 2 && (be.Uint16(b) == 0xfffe || be.Uint16(b) == 0xfeff ||
		len(b) >= 4 && (be.Uint32(b) == 0xfeff || be.Uint32(b) == 0xfffe))
}

// Fixed-width INFO, ID3v1 and AIFF fields may be zero padded. Complete
// the last code unit first, then drop whole units of trailing padding.
func fixedUnicode(b []byte) (string, bool) {
	end := len(bytes.TrimRight(b, "\x00"))
	limit := min(len(b), (end+3)&^3)
	f, err := charset.Detect(b[:limit], "")
	if err != nil || !(strings.HasPrefix(f.Name, "UTF-16") || strings.HasPrefix(f.Name, "UTF-32")) {
		return "", false
	}
	width := 2
	if strings.HasPrefix(f.Name, "UTF-32") {
		width = 4
	}
	end = min(len(b), max(width, (end+width-1)/width*width))
	value, _, err := charset.Decode(b[:end], f.Name, MaxText)
	return string(value), err == nil
}

func legacy(b []byte) string {
	text := bytes.TrimRight(b, "\x00")
	if wideBOM(b) || bytes.IndexByte(text, 0) >= 0 {
		if value, ok := fixedUnicode(b); ok {
			return value
		}
	}
	b = text
	if fastText(b) {
		return string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	}
	return oldText(b, true)
}

func oldText(b []byte, latinFallback bool) string {
	if value, format, e := charset.Decode(b, "", MaxText); e == nil {
		// Never accept substitutions or byte aliases in a guessed tag.
		if format.Name == "UTF-8" {
			return string(value)
		}
		text := value
		if format.JoinedBOM(b) {
			text = append([]byte("\xef\xbb\xbf"), value...)
		}
		roundtrip, err := charset.Codec(format.Name).NewEncoder().Bytes(text)
		if err == nil && bytes.Equal(roundtrip, b[format.BOM:]) {
			return string(value)
		}
	}
	if !latinFallback {
		return strings.ToValidUTF8(string(b), "�")
	}
	v, _ := charset.Codec("Latin-1").NewDecoder().Bytes(b)
	return string(v)
}

// Legacy Vorbis and APE writers sometimes store local bytes despite their
// UTF-8 contract. Keep normal UTF-8 values on the direct path. Native edits
// copy unchanged entries verbatim and write changed fields in UTF-8.
func commentText(b []byte) (string, error) {
	if utf8.Valid(b) && !bytes.HasPrefix(b, []byte("+/v")) && (len(b) == 0 || b[0] != 0x1b) {
		return string(b), nil
	}
	s := oldText(b, false)
	if strings.ContainsAny(s, "\x00\ufffd") {
		return "", errLayout
	}
	return s, nil
}
