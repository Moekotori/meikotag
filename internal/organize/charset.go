package organize

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"meikotag/internal/charset"
)

func codec(id string) encoding.Encoding { return charset.Codec(id) }
func knownCharset(id string) bool       { return codec(id) != nil }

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
