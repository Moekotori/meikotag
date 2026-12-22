package playlist

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

type charset struct {
	bom   []byte
	codec encoding.Encoding
}

func (c charset) encode(text []byte) ([]byte, error) {
	var err error
	if c.codec != nil {
		text, err = c.codec.NewEncoder().Bytes(text)
		if err != nil {
			return nil, errors.New("新文件名无法用歌单原编码表示")
		}
	}
	if len(c.bom) > 0 {
		text = append(bytes.Clone(c.bom), text...)
	}
	return text, nil
}

func decode(raw []byte) ([]byte, charset, error) {
	var c charset
	data := raw
	switch {
	case bytes.HasPrefix(raw, []byte{0xef, 0xbb, 0xbf}):
		c.bom, data = raw[:3], raw[3:]
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}):
		c.bom, data = raw[:2], raw[2:]
		c.codec = unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)
	case bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		c.bom, data = raw[:2], raw[2:]
		c.codec = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)
	case len(raw) >= 6 && raw[1] == 0 && raw[3] == 0 && raw[5] == 0:
		c.codec = unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)
	case len(raw) >= 6 && raw[0] == 0 && raw[2] == 0 && raw[4] == 0:
		c.codec = unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)
	case !utf8.Valid(raw):
		c.codec = simplifiedchinese.GB18030
	}
	bad := errors.New("无法无损识别歌单编码")
	if c.codec != nil {
		var err error
		data, err = c.codec.NewDecoder().Bytes(data)
		if err != nil {
			return nil, c, bad
		}
		roundtrip, err := c.encode(data)
		if err != nil || !bytes.Equal(roundtrip, raw) {
			return nil, c, bad
		}
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, c, bad
	}
	return data, c, nil
}
