package playlist

import (
	"bytes"
	"errors"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	textcodec "meikotag/internal/charset"
)

type charset struct {
	bom    []byte
	codec  encoding.Encoding
	joined bool
}

func (c charset) encode(text []byte) ([]byte, error) {
	var err error
	if c.codec != nil {
		if c.joined {
			text = append([]byte("\xef\xbb\xbf"), text...)
		}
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
	data, format, err := textcodec.Decode(raw, "", MaxBytes*2)
	if err != nil {
		return nil, c, errors.New("无法无损识别歌单编码")
	}
	c.bom = raw[:format.BOM]
	c.joined = format.JoinedBOM(raw)
	if format.Name != "UTF-8" {
		c.codec = textcodec.Codec(format.Name)
		roundtrip, err := c.encode(data)
		if err != nil || !bytes.Equal(roundtrip, raw) {
			return nil, c, errors.New("无法无损识别歌单编码")
		}
	}
	return data, c, nil
}

// Some encoders map unsupported lookalikes to existing bytes. Recheck
// the rewritten paths too before handing a candidate to the filesystem.
func (c charset) encodeChecked(text []byte) ([]byte, error) {
	if !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
		return nil, errors.New("歌单路径文字无效")
	}
	out, err := c.encode(text)
	if err == nil && c.codec != nil {
		again, e := c.codec.NewDecoder().Bytes(out[len(c.bom):])
		if c.joined {
			again = bytes.TrimPrefix(again, []byte("\xef\xbb\xbf"))
		}
		if e != nil || !bytes.Equal(again, text) {
			return nil, errors.New("新文件名无法用歌单原编码无损表示")
		}
	}
	return out, err
}
