package charset

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

// Format keeps the BOM outside the decoder so that a playlist can be
// round-tripped including its original byte order and absence of a BOM.
type Format struct {
	Name        string
	BOM         int
	Alternative string // Close runner-up for short auto-detected inputs only.
}

var (
	ErrUnknown  = errors.New("未知字符编码")
	ErrInvalid  = errors.New("编码无法识别，请手动选择字符集")
	ErrTooLarge = errors.New("解码后的文字超过大小限制")
)

// JoinedBOM means that U+FEFF participates in the codec's initial state.
// It must travel through the converter with the text on both read and write.
func (f Format) JoinedBOM(raw []byte) bool {
	switch f.Name {
	case "UTF-7":
		return f.BOM == 0 && shiftedSignature(raw)
	case "BOCU-1":
		return bytes.HasPrefix(raw, []byte("\xfb\xee\x28"))
	case "SCSU":
		return bytes.HasPrefix(raw, []byte("\x0e\xfe\xff"))
	}
	return false
}

func mark(b []byte) Format {
	switch {
	case bytes.HasPrefix(b, []byte("\xfb\xee\x28")) && Codec("BOCU-1") != nil:
		return Format{Name: "BOCU-1"}
	case bytes.HasPrefix(b, []byte("\x0e\xfe\xff")) && Codec("SCSU") != nil:
		return Format{Name: "SCSU"}
	case bytes.HasPrefix(b, []byte("\x00\x00\xff\xfe")):
		return Format{Name: "UTF-32 2143", BOM: 4}
	case bytes.HasPrefix(b, []byte("\xfe\xff\x00\x00")):
		return Format{Name: "UTF-32 3412", BOM: 4}
	case bytes.HasPrefix(b, []byte("+/v8-")):
		return Format{Name: "UTF-7", BOM: 5}
	case bytes.HasPrefix(b, []byte("\xff\xfe\x00\x00")):
		return Format{Name: "UTF-32 LE", BOM: 4}
	case bytes.HasPrefix(b, []byte("\x00\x00\xfe\xff")):
		return Format{Name: "UTF-32 BE", BOM: 4}
	case bytes.HasPrefix(b, []byte("\xef\xbb\xbf")):
		return Format{Name: "UTF-8", BOM: 3}
	case bytes.HasPrefix(b, []byte("\xff\xfe")):
		return Format{Name: "UTF-16 LE", BOM: 2}
	case bytes.HasPrefix(b, []byte("\xfe\xff")):
		return Format{Name: "UTF-16 BE", BOM: 2}
	}
	return Format{}
}

// A timestamp, XML declaration or file name is usually enough to establish
// byte order. Never infer UTF-16 from just one NUL or an isolated CJK word.
func unmarked(b []byte) string {
	if len(b) < 6 || len(b)%2 != 0 {
		return ""
	}
	b = b[:min(4096, len(b))]
	if bytes.IndexByte(b, 0) < 0 {
		return ""
	}
	if len(b)%4 == 0 && len(b) >= 8 {
		le, be := true, true
		for i := 0; i < len(b); i += 4 {
			le = le && b[i+3] == 0 && b[i+2] <= 16
			be = be && b[i] == 0 && b[i+1] <= 16
			if !le && !be {
				break
			}
		}
		if le != be {
			if le {
				return "UTF-32 LE"
			}
			return "UTF-32 BE"
		}
	}
	var run, count [2]int
	for i := 0; i < len(b); i += 2 {
		for zero := range 2 {
			c := b[i+1-zero]
			if b[i+zero] == 0 && (c >= 32 && c <= 126 || c == '\t' || c == '\r' || c == '\n') {
				run[zero]++
				count[zero]++
			} else {
				run[zero] = 0
			}
			if run[zero] >= 6 {
				return [2]string{"UTF-16 BE", "UTF-16 LE"}[zero]
			}
		}
	}
	for zero := range 2 {
		if count[zero] >= 3 && count[zero]*4 >= len(b) && count[1-zero] == 0 && b[zero] == 0 && b[zero+2] == 0 && b[zero+4] == 0 {
			return [2]string{"UTF-16 BE", "UTF-16 LE"}[zero]
		}
	}
	return ""
}

// Detect returns a candidate. Decode still checks the entire stream.
// A forced encoding never silently switches to a different code page.
func Detect(b []byte, hint string) (Format, error) {
	f := mark(b)
	if hint != "" && hint != "自动" {
		c := lookup(hint)
		if c.name == "" {
			// Generic Unicode labels do not specify the byte order. Require
			// a matching BOM or sufficient evidence in the data itself.
			var prefix string
			switch key(hint) {
			case "utf16", "ucs2":
				prefix = "UTF-16 "
			case "utf32", "ucs4":
				prefix = "UTF-32 "
			default:
				return Format{}, ErrUnknown
			}
			if f.Name == "" {
				f.Name = unmarked(b)
			}
			if !strings.HasPrefix(f.Name, prefix) {
				return Format{}, ErrInvalid
			}
			return f, nil
		}
		if f.Name != "" && f.Name != c.name {
			return Format{}, ErrInvalid
		}
		f.Name = c.name
		return f, nil
	}
	if f.Name != "" {
		return f, nil
	}
	if name := unmarked(b); name != "" {
		return Format{Name: name}, nil
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return Format{}, ErrInvalid
	}
	if label := declaration(b); label != "" {
		switch key(label) {
		case "utf16", "utf16le", "utf16be", "utf32", "utf32be", "utf32le":
			// Some already-converted UTF-8 XML still declares wide text.
			// A real wide XML prolog was recognized above.
			if !utf8.Valid(b) {
				return Format{}, ErrInvalid
			}
		default:
			name := lookup(label).name
			if name == "" {
				return Format{}, ErrUnknown
			}
			return Format{Name: name}, nil
		}
	}
	if shiftedSignature(b) && ascii(b) {
		return Format{Name: "UTF-7"}, nil
	}
	if bytes.IndexByte(b, 0x1b) >= 0 {
		if name := escapeEncoding(b); name != "" {
			if Codec(name) == nil {
				return Format{}, ErrUnknown
			}
			return Format{Name: name}, nil
		}
	}
	if bytes.Contains(b, []byte("~{")) && bytes.Contains(b, []byte("~}")) && ascii(b) {
		return Format{Name: "HZ-GB-2312"}, nil
	}
	if utf8.Valid(b) {
		return Format{Name: "UTF-8"}, nil
	}
	if bytes.IndexByte(b, 0xed) >= 0 && looksLikeCESU(b) {
		return Format{Name: "CESU-8"}, nil
	}
	return guessLegacy(b), nil
}

func ascii(b []byte) bool {
	for _, v := range b {
		if v >= 128 {
			return false
		}
	}
	return true
}

// UTF-8 is a zero-copy path. All other inputs are converted once after
// sampling. A decoder replacing broken bytes cannot supply an editable value.
func Decode(b []byte, hint string, limit int) ([]byte, Format, error) {
	if len(b) > limit {
		return nil, Format{}, ErrTooLarge
	}
	f, err := Detect(b, hint)
	if err != nil {
		return nil, f, err
	}
	joined := f.JoinedBOM(b)
	b = b[f.BOM:]
	if f.Name != "UTF-8" {
		b, err = Codec(f.Name).NewDecoder().Bytes(b)
		if joined {
			b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
		}
		if err != nil || bytes.Contains(b, []byte("\ufffd")) {
			return nil, f, ErrInvalid
		}
	}
	if len(b) > limit {
		return nil, f, ErrTooLarge
	}
	if !utf8.Valid(b) {
		return nil, f, ErrInvalid
	}
	// A single-byte decoder can also turn a binary blob into valid UTF-8.
	// Refuse C0 control bytes other than text spacing and line breaks.
	for _, v := range b {
		if v < 32 && v != '\t' && v != '\r' && v != '\n' && v != '\f' {
			return nil, f, ErrInvalid
		}
	}
	return b, f, nil
}
