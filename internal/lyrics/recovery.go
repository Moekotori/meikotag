package lyrics

import (
	"encoding/json"
	"errors"
	"slices"
)

// A workbench snapshot is not an export. It can represent partial cues,
// uncommitted named tracks, and unknown ECHO extension fields.
type snapshot struct {
	Sheet         *Sheet
	Tags, Headers map[string][]string
	Base          []Cue
	Blocked       map[string]bool
	Root          map[string]json.RawMessage
	Offset        int64
	Initial       string
	TTML          string
	Imported      bool
	Origins       map[int]sourceSnapshot
}
type sourceSnapshot struct {
	Fields   map[string]json.RawMessage
	Original Cue
	Words    map[int]map[string]json.RawMessage
}

func (s *Sheet) Frozen() *Sheet {
	n := s.Clone()
	for i := range n.Cues {
		n.Cues[i].Words = slices.Clone(n.Cues[i].Words)
	}
	return n
}
func (s *Sheet) Snapshot() ([]byte, error) {
	v := snapshot{Sheet: s, TTML: s.originalTTML, Tags: s.tags, Headers: s.headers, Base: s.base, Blocked: s.blocked, Root: s.root, Offset: s.offset, Initial: s.initialMode, Imported: s.imported, Origins: make(map[int]sourceSnapshot)}
	for i, c := range s.Cues {
		x := sourceSnapshot{}
		if c.source != nil {
			x.Fields = c.source.fields
			x.Original = c.source.original
		}
		for j, w := range c.Words {
			if w.source != nil {
				if x.Words == nil {
					x.Words = make(map[int]map[string]json.RawMessage)
				}
				x.Words[j] = w.source.fields
			}
		}
		if x.Fields != nil || x.Words != nil {
			v.Origins[i] = x
		}
	}
	return json.Marshal(v)
}
func RestoreSheet(b []byte) (*Sheet, error) {
	var v snapshot
	if e := json.Unmarshal(b, &v); e != nil {
		return nil, e
	}
	s := v.Sheet
	if s == nil || s.Key == "" || len(s.Cues) == 0 || len(s.Cues) > MaxLines {
		return nil, errors.New("歌词工作台备份无效")
	}
	s.originalTTML = v.TTML
	s.tags, s.headers, s.base, s.blocked, s.root, s.offset, s.initialMode, s.imported = v.Tags, v.Headers, v.Base, v.Blocked, v.Root, v.Offset, v.Initial, v.Imported
	if s.headers == nil {
		s.headers = map[string][]string{}
	}
	if s.blocked == nil {
		s.blocked = map[string]bool{}
	}
	for i, x := range v.Origins {
		if i < 0 || i >= len(s.Cues) {
			continue
		}
		if x.Fields != nil {
			s.Cues[i].source = &cueSource{fields: x.Fields, original: x.Original}
		}
		for j, f := range x.Words {
			if j >= 0 && j < len(s.Cues[i].Words) {
				s.Cues[i].Words[j].source = &wordSource{fields: f}
			}
		}
	}
	return s, nil
}
func (s *Sheet) SameLyrics(tags map[string][]string) bool {
	for _, k := range []string{Main, Trans, Roman, Kana, Word, "LYRICS:ECHO", s.Key} {
		if !slices.Equal(tags[k], s.tags[k]) {
			return false
		}
	}
	return true
}
