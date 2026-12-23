package lyrics

import (
	"bytes"
	"errors"
	"strings"

	"meikotag/internal/charset"
)

func Charsets() []string { return charset.Names() }

// Text exports always use UTF-8. Never alter declarations in the editor.
func UTF8Text(text string) string { return charset.UTF8Header(text) }

func Decode(b []byte, hint string) (Document, error) {
	if bytes.HasPrefix(b, []byte("krc1")) || bytes.HasPrefix(b, []byte{0x98, 0x25, 0xb0, 0xac}) {
		return Document{}, errors.New("无法识别该二进制歌词，请导入文本版歌词")
	}
	data, format, err := charset.Decode(b, hint, MaxBytes)
	if errors.Is(err, charset.ErrTooLarge) {
		return Document{}, errors.New("解码后的歌词超过 4 MiB")
	}
	if err != nil {
		return Document{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return Document{strings.ReplaceAll(text, "\r", "\n"), format.Name}, nil
}
