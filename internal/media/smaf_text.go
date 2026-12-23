package media

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"meikotag/internal/charset"
)

var smafKeys = map[string]string{
	"ST": "TITLE", "AN": "ARTIST", "WW": "LYRICIST", "SW": "COMPOSER", "AW": "ARRANGER", "CR": "COPYRIGHT",
}
var smafCharsets = map[byte]string{
	0: "Shift JIS", 1: "Latin-1", 2: "EUC-KR", 3: "HZ-GB-2312", 4: "Big5", 5: "KOI8-R", 0x22: "UTF-7", 0x23: "UTF-8",
}

type smafEntry struct {
	key, value string
	raw        []byte
}
type smafText struct {
	code       byte
	binary     bool
	start, end int
	entries    []smafEntry
}

// CNTI strings are comma-separated with backslash escapes. Decode text
// before interpreting escapes: a Shift JIS trail byte may also be 0x5c.
func (t *smafText) parse(b []byte) error {
	c := charset.Codec(smafCharsets[t.code])
	if c == nil || smafCharsets[t.code] == "" {
		return errCompanion
	}
	decode := func(raw []byte) (string, error) {
		text, e := c.NewDecoder().Bytes(raw)
		if e != nil || !utf8.Valid(text) || bytes.ContainsRune(text, utf8.RuneError) {
			return "", errCompanion
		}
		back, e := c.NewEncoder().Bytes(text)
		if e != nil || !bytes.Equal(back, raw) {
			return "", errCompanion
		}
		return string(text), nil
	}
	if t.binary {
		for len(b) > 0 {
			if len(b) < 4 || len(t.entries) > 256 {
				return errCompanion
			}
			n := 4 + int(be.Uint16(b[2:]))
			if n > len(b) {
				return errCompanion
			}
			v, e := decode(b[4:n])
			if e != nil {
				return e
			}
			t.entries = append(t.entries, smafEntry{string(b[:2]), v, b[:n]})
			b = b[n:]
		}
		return nil
	}
	text, e := decode(b)
	if e != nil {
		return e
	}
	for len(text) > 0 {
		if len(text) < 4 || text[2] != ':' || len(t.entries) > 256 {
			return errCompanion
		}
		var value strings.Builder
		i := 3
		for i < len(text) && text[i] != ',' {
			if text[i] == '\\' {
				i++
				if i >= len(text) {
					return errCompanion
				}
			}
			value.WriteByte(text[i])
			i++
		}
		if i == len(text) {
			return errCompanion
		}
		t.entries = append(t.entries, smafEntry{text[:2], value.String(), []byte(text[:i+1])})
		text = text[i+1:]
	}
	return nil
}

func (t smafText) edit(p Patch) ([]byte, byte, error) {
	code := t.code
	c := charset.Codec(smafCharsets[code])
	if c == nil || smafCharsets[code] == "" {
		return nil, code, errCompanion
	}
	var data []byte
	for _, entry := range t.entries {
		if _, ok := p.Tags[smafKeys[entry.key]]; !ok {
			data = append(data, entry.raw...)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(smafKeys)) {
		v := p.Tags.First(smafKeys[k])
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "\r\n") || len(v) > 4096 {
			return nil, code, errCompanion
		}
		if t.binary {
			raw, e := c.NewEncoder().String(v)
			if e != nil || len(raw) > 65535 {
				return nil, code, errCompanion
			}
			data = be.AppendUint16(append(data, k...), uint16(len(raw)))
			data = append(data, raw...)
		} else {
			v = strings.ReplaceAll(strings.ReplaceAll(v, "\\", "\\\\"), ",", "\\,")
			data = append(data, k+":"+v+","...)
		}
	}
	if !t.binary {
		raw, e := c.NewEncoder().Bytes(data)
		if e != nil {
			if len(t.entries) != 0 {
				return nil, code, errCompanion
			}
			return data, 0x23, nil // first text in an empty CNTI
		}
		data = raw
	}
	return data, code, nil
}

// Dch is a binary metadata subchunk of OPDA. Keep the other OPDA
// subchunks, voice parameters and all unknown option fields untouched.
func smafMetadata(f *os.File, b []byte, size int64) (smafText, []byte, error) {
	var t smafText
	if len(b) < 21 || string(b[8:12]) != "CNTI" {
		return t, nil, errCompanion
	}
	cnt := int64(be.Uint32(b[12:]))
	if cnt < 5 || cnt > 65535 || cnt+24 > size {
		return t, nil, errCompanion
	}
	end := cnt + 16
	h, e := headerAt(f, b, end, 8)
	if e != nil {
		return t, nil, e
	}
	opda := string(h[:4]) == "OPDA"
	if opda {
		n := int64(be.Uint32(h[4:]))
		if n > 65535 || end+8+n > size {
			return t, nil, errCompanion
		}
		end += 8 + n
	}
	head, e := headerAt(f, b, 0, end)
	if e != nil {
		return t, nil, e
	}
	t.code, t.start, t.end = head[18], 21, int(cnt)+16
	if e = t.parse(head[t.start:t.end]); e != nil {
		return t, nil, e
	}
	if opda {
		at := int(cnt) + 24
		body := head[at:]
		if len(body) > 0 && len(body) >= 3 && body[2] == ':' {
			// FFmpeg's flat OPDA contains a vendor string.
			other := smafText{code: t.code}
			if e = other.parse(body); e != nil {
				return t, nil, e
			}
			for _, v := range other.entries {
				if smafKeys[v.key] != "" {
					return t, nil, errCompanion
				}
			}
		} else {
			found := false
			for len(body) > 0 {
				if len(body) < 8 {
					return t, nil, errCompanion
				}
				n := int64(be.Uint32(body[4:]))
				if n > int64(len(body))-8 {
					return t, nil, errCompanion
				}
				if string(body[:3]) == "Dch" {
					if found {
						return t, nil, errCompanion
					}
					for _, v := range t.entries {
						if smafKeys[v.key] != "" {
							return t, nil, errCompanion
						}
					}
					t = smafText{code: body[3], binary: true, start: at + 8, end: at + 8 + int(n)}
					if e = t.parse(body[8 : 8+n]); e != nil {
						return t, nil, e
					}
					found = true
				}
				body = body[8+n:]
				at += 8 + int(n)
			}
		}
	}
	return t, head, nil
}
