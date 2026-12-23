package media

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func soxChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(8192, old.Size))
	if e != nil {
		return nil, e
	}
	var o byteOrder = le
	if string(b[:4]) == "XoS." {
		o = be
	}
	at, n := int64(o.Uint32(b[4:]))+4, int64(o.Uint32(b[28:]))
	if at > int64(len(b)) || at < 32+n || len(bytes.Trim(b[32+n:at], "\x00")) != 0 {
		return nil, errCompanion
	}
	text := p.Tags.First("COMMENT")
	if len(text) > 8192-32 {
		return nil, errCompanion
	}
	fields := make([]byte, 4+(len(text)+7)&^7)
	o.PutUint32(fields, uint32(len(fields)-4))
	copy(fields[4:], text)
	return []splice{{4, 8, o.AppendUint32(nil, 24+uint32(len(fields)))}, {28, at, fields}}, nil
}

func sdxChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(8192, old.Size))
	if e != nil {
		return nil, e
	}
	i := bytes.IndexByte(b, 0x1a)
	if i < 4 || i+3 > len(b) {
		return nil, errLayout
	}
	v := p.Tags.First("TITLE")
	if len(v) > 255 || i+28+len(v) > 8192 {
		return nil, errCompanion
	}
	return []splice{{int64(i + 2), int64(i+3) + int64(b[i+2]), append([]byte{byte(len(v))}, v...)}}, nil
}

func vocChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 26)
	if e != nil {
		return nil, e
	}
	start := int64(le.Uint16(h[20:]))
	end := start
	for pos := start; pos < old.Size; {
		b, e := readAt(f, pos, min(4, old.Size-pos))
		if e != nil {
			return nil, e
		}
		if b[0] == 0 {
			break
		}
		if len(b) < 4 {
			return nil, errLayout
		}
		next := pos + 4 + int64(le.Uint32(b)>>8)
		if next > old.Size {
			return nil, errLayout
		}
		if b[0] == 5 {
			if end != start || next-pos > 4100 {
				return nil, errCompanion
			}
			start, end = pos, next
		}
		pos = next
	}
	v := p.Tags.First("COMMENT")
	if len(v) > 4095 {
		return nil, errCompanion
	}
	var data []byte
	if v != "" {
		data = le.AppendUint32(nil, uint32(len(v)+1)<<8|5)
		data = append(append(data, v...), 0)
	}
	return []splice{{start, end, data}}, nil
}

func sphereString(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	_, s, ok := strings.Cut(s, " ")
	if !ok {
		return ""
	}
	typ, v, ok := strings.Cut(strings.TrimSpace(s), " ")
	if !ok || !strings.HasPrefix(typ, "-s") {
		return ""
	}
	n, e := strconv.Atoi(typ[2:])
	if e != nil || n < 1 || n > len(v) {
		return ""
	}
	return fixedField([]byte(v[:n]))
}

// Keep sample layout, the header size and the byte offset of the recording.
// Only typed identifiers and the padding following end_head are changed.
func sphereChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(8192, old.Size))
	if e != nil {
		return nil, e
	}
	n, e := strconv.Atoi(strings.TrimSpace(string(b[8:15])))
	if e != nil || n < 16 || n > len(b) {
		return nil, errLayout
	}
	raw := b[16:n]
	var body []byte
	names := map[string]string{"utterance_id": "TITLE", "speaker_id": "ARTIST"}
	for len(raw) > 0 {
		line, rest, ok := bytes.Cut(raw, []byte{'\n'})
		if !ok {
			return nil, errCompanion
		}
		namesplit := bytes.Fields(line)
		if len(namesplit) == 1 && string(namesplit[0]) == "end_head" {
			if len(bytes.Trim(rest, "\x00 \t\r\n")) != 0 {
				return nil, errCompanion
			}
			for _, name := range []string{"utterance_id", "speaker_id"} {
				v := p.Tags.First(names[name])
				if v == "" {
					continue
				}
				if len(v) > 1024 || strings.ContainsAny(v, "\r\n\t") {
					return nil, errCompanion
				}
				body = fmt.Appendf(body, "%s -s%d %s\n", name, len(v), v)
			}
			body = append(body, "end_head\n"...)
			if len(body) > n-16 {
				return nil, errCompanion
			}
			for len(body) < n-16 {
				body = append(body, ' ')
			}
			return []splice{{16, int64(n), body}}, nil
		}
		var k string
		if len(namesplit) > 0 {
			k = names[string(namesplit[0])]
		}
		if _, ok := p.Tags[k]; !ok {
			body = append(append(body, line...), '\n')
		} else if sphereString(line) == "" {
			return nil, errCompanion
		}
		raw = rest
	}
	return nil, errLayout
}
