package organize

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

func codec(id string) encoding.Encoding {
	switch id {
	case "Latin-1":
		return charmap.ISO8859_1
	case "Windows-1252":
		return charmap.Windows1252
	case "Windows-1251":
		return charmap.Windows1251
	case "GB18030":
		return simplifiedchinese.GB18030
	case "Big5":
		return traditionalchinese.Big5
	case "Shift JIS":
		return japanese.ShiftJIS
	case "EUC-JP":
		return japanese.EUCJP
	case "EUC-KR":
		return korean.EUCKR
	case "UTF-8":
		return unicode.UTF8
	}
	return nil
}
func knownCharset(id string) bool { return codec(id) != nil }

// Recover the bytes represented by a wrong decoding. Never silently accept
// replacement characters, an approximation or a non-reversible conversion.
func Recode(s, from, to string) (string, error) {
	source, dest := codec(from), codec(to)
	if source == nil || dest == nil {
		return "", errors.New("未知字符编码")
	}
	raw, err := source.NewEncoder().Bytes([]byte(s))
	if err != nil {
		return "", errors.New("原显示编码无法还原这段文字")
	}
	check, err := source.NewDecoder().String(string(raw))
	if err != nil || check != s {
		return "", errors.New("原显示编码无法无损还原")
	}
	out, err := dest.NewDecoder().Bytes(raw)
	if err != nil || !utf8.Valid(out) || bytes.Contains(out, []byte("�")) || bytes.IndexByte(out, 0) >= 0 {
		return "", errors.New("目标编码存在无效字符，保留原值")
	}
	checkBytes, err := dest.NewEncoder().Bytes(out)
	if err != nil || !bytes.Equal(raw, checkBytes) {
		return "", errors.New("目标编码无法无损往返，保留原值")
	}
	return string(out), nil
}
