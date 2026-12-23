package media

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// Known aliases are matched case-insensitively. Copy every unrelated
// record (including library references and timing lines) as original bytes.
type lineTags struct {
	names   map[string]string
	aliases map[string]string
	sap     bool
}

func (l lineTags) change(raw []byte, p Patch) ([]byte, error) {
	if bytes.IndexByte(raw, 0) >= 0 {
		return nil, errCompanion
	}
	keys := make(map[string]string, len(l.names)+len(l.aliases))
	for key, name := range l.names {
		keys[strings.ToUpper(name)] = key
	}
	maps.Copy(keys, l.aliases)
	sep, eol := "=", "\n"
	if l.sap {
		sep, eol = " ", "\r\n"
	} else if bytes.Contains(raw, []byte("\r\n")) {
		eol = "\r\n"
	}
	var added, keep []byte
	for _, key := range slices.Sorted(maps.Keys(p.Tags)) {
		name := l.names[key]
		v := p.Tags.First(key)
		if name == "" || len(v) > 65536 || strings.ContainsAny(v, "\r\n") || l.sap && (strings.ContainsRune(v, '"') || len(v) > 127) {
			return nil, errCompanion
		}
		if v == "" {
			continue
		}
		if l.sap {
			v = "\"" + v + "\""
		}
		added = append(added, name+sep+v+eol...)
	}
	for len(raw) > 0 {
		line, rest, has := bytes.Cut(raw, []byte{'\n'})
		n := len(line)
		if has {
			n++
		}
		k, _, ok := bytes.Cut(bytes.TrimSpace(line), []byte(sep))
		key := keys[strings.ToUpper(strings.TrimSpace(string(k)))]
		if _, changed := p.Tags[key]; !ok || !changed {
			keep = append(keep, raw[:n]...)
		}
		raw = rest
	}
	return append(added, keep...), nil
}

var auLines = lineTags{names: map[string]string{
	"TITLE": "Title", "ARTIST": "Artist", "ALBUM": "Album", "TRACKNUMBER": "Track", "GENRE": "Genre",
	"COMMENT": "Comment", "COPYRIGHT": "Copyright", "DATE": "Date", "LYRICS": "Lyrics",
}}

func auChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 24)
	if e != nil {
		return nil, e
	}
	pos := int64(be.Uint32(h[4:]))
	if pos < 24 || pos > 65536 {
		return nil, errCompanion
	}
	area, e := readAt(f, 24, pos-24)
	if e != nil {
		return nil, e
	}
	next, e := auLines.change(bytes.TrimRight(area, "\x00"), p)
	if e != nil {
		return nil, e
	}
	next = bytes.TrimRight(next, "\r\n")
	next = append(next, make([]byte, 8-len(next)%8)...)
	if len(next) > 65536-24 {
		return nil, errCompanion
	}
	return []splice{{4, 8, be.AppendUint32(nil, 24+uint32(len(next)))}, {24, pos, next}}, nil
}

var sapLines = lineTags{names: map[string]string{"ARTIST": "AUTHOR", "TITLE": "NAME", "DATE": "DATE"}, sap: true}

func sapChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	b, e := readAt(f, 0, min(old.Size, 8192))
	if e != nil {
		return nil, e
	}
	at := bytes.Index(b, []byte{255, 255})
	if at < 10 {
		return nil, errLayout
	}
	data, e := sapLines.change(b[5:at], p)
	if e != nil || len(data)+11 > 8192 {
		return nil, errCompanion
	}
	return []splice{{5, int64(at), data}}, nil
}

var psfLines = lineTags{
	names: map[string]string{"ARTIST": "artist", "TITLE": "title", "ALBUM": "game", "COMPOSER": "composer", "COPYRIGHT": "copyright",
		"DATE": "year", "GENRE": "genre", "COMMENT": "comment", "TRACKNUMBER": "tracknumber", "ENCODEDBY": "psfby"},
	aliases: map[string]string{"ALBUM": "ALBUM", "USFBY": "ENCODEDBY", "GSFBY": "ENCODEDBY"},
}

func psfChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 16)
	if e != nil {
		return nil, e
	}
	end := 16 + int64(le.Uint32(h[4:])) + int64(le.Uint32(h[8:]))
	if end > old.Size || old.Size-end > 256<<10 {
		return nil, errLayout
	}
	var body []byte
	if end < old.Size {
		raw, e := readAt(f, end, old.Size-end)
		if e != nil {
			return nil, e
		}
		if !bytes.HasPrefix(raw, []byte("[TAG]")) {
			return nil, errLayout
		}
		body = bytes.TrimRight(raw[5:], "\x00")
	}
	next, e := psfLines.change(body, p)
	if e != nil {
		return nil, e
	}
	// A UTF-8 flag also changes how a player interprets library names.
	// Never switch a non-UTF-8 file to UTF-8 just to fit the new title.
	for k := range p.Tags {
		v := p.Tags.First(k)
		if len(v) == utf8.RuneCountInString(v) {
			continue
		}
		if !utf8.Valid(body) {
			return nil, errCompanion
		}
		hasFlag := false
		for line := range bytes.SplitSeq(body, []byte{'\n'}) {
			name, flag, ok := bytes.Cut(line, []byte{'='})
			if ok && bytes.EqualFold(bytes.TrimSpace(name), []byte("utf8")) {
				if string(bytes.TrimSpace(flag)) != "1" {
					return nil, errCompanion
				}
				hasFlag = true
			}
		}
		if !hasFlag {
			next = append([]byte("utf8=1\n"), next...)
		}
		break
	}
	if len(next)+5 > 256<<10 {
		return nil, errCompanion
	}
	return []splice{{end, old.Size, append([]byte("[TAG]"), next...)}}, nil
}
