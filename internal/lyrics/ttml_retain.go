package lyrics

import (
	"encoding/xml"
	"html"
	"io"
	"slices"
	"strings"
)

func ttmlRole(role, def string) string {
	switch strings.ToLower(role) {
	case "x-translation", "translation", "x-trans":
		return Trans
	case "x-roman", "x-romanization", "romanization", "x-transliteration":
		return Roman
	case "x-kana", "kana":
		return Kana
	case "x-bg", "background", "x-background":
		return "backing"
	}
	return def
}

func equalTTML(a, b Cue) bool {
	return a.Start == b.Start && a.End == b.End && a.Text == b.Text && a.Agent == b.Agent && a.AgentName == b.AgentName && a.Backing == b.Backing && a.Part == b.Part && a.Translation == b.Translation && a.Roman == b.Roman && a.Kana == b.Kana && slices.EqualFunc(a.Words, b.Words, func(x, y Beat) bool { return x.Text == y.Text && x.Start == y.Start && x.End == y.End })
}

// Change only complete quoted attribute values. The namespace spelling,
// whitespace, comments, other attributes and surrounding markup stay intact.
func editAttr(tag, key, value string) string {
	start := strings.IndexAny(tag, " \t\r\n")
	for start >= 0 && start < len(tag) {
		eq := strings.IndexByte(tag[start:], '=')
		if eq < 0 {
			break
		}
		eq += start
		name := strings.TrimSpace(tag[start:eq])
		quote := strings.IndexAny(tag[eq+1:], "\"'")
		if quote < 0 {
			break
		}
		quote += eq + 1
		end := strings.IndexByte(tag[quote+1:], tag[quote])
		if end < 0 {
			break
		}
		end += quote + 1
		if name == key {
			if value == "" {
				return tag[:start] + tag[end+1:]
			}
			return tag[:quote+1] + value + tag[end:]
		}
		start = end + 1
	}
	if value == "" {
		return tag
	}
	pos := len(tag) - 1
	if pos > 0 && tag[pos-1] == '/' {
		pos--
	}
	return tag[:pos] + " " + key + `="` + value + `"` + tag[pos:]
}
func retimeTTML(tag string, oldStart, oldEnd, start, end int64) string {
	if oldStart == start && oldEnd == end {
		return tag
	}
	if oldStart != start {
		begin := ""
		if start >= 0 {
			begin = SubtitleTime(start, true)
		}
		tag = editAttr(tag, "begin", begin)
	}
	if oldEnd != end || oldStart != start && strings.Contains(tag, "dur") {
		tag = editAttr(tag, "dur", "")
		finish := ""
		if end > 0 {
			finish = SubtitleTime(end, true)
		}
		tag = editAttr(tag, "end", finish)
	}
	return tag
}

// A direct edit is accepted only when the resulting TTML parses back to
// exactly the requested rows, human text, roles and word times. Structural
// edits use the regular renderer after the UI has shown its loss warning.
func (s *Sheet) retainedTTML() (string, bool) {
	raw := s.originalTTML
	if raw == "" {
		return "", false
	}
	old, err := ttmlCues(raw)
	if err != nil || len(old) != len(s.Cues) {
		return "", false
	}
	if slices.EqualFunc(old, s.Cues, equalTTML) {
		return raw, true
	}
	d := xml.NewDecoder(strings.NewReader(raw))
	var out strings.Builder
	var stack []spanState
	var a, b Cue
	row, word, last := 0, 0, 0
	writing := false
	for {
		start := int(d.InputOffset())
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", false
		}
		end := int(d.InputOffset())
		text := raw[start:end]
		replace := func(v string) {
			if v == text {
				return
			}
			out.WriteString(raw[last:start])
			out.WriteString(v)
			last = end
		}
		switch el := tok.(type) {
		case xml.StartElement:
			name := el.Name.Local
			if name == "p" {
				if row >= len(s.Cues) {
					return "", false
				}
				a, b = old[row], s.Cues[row]
				row++
				if len(a.Words) != len(b.Words) {
					return "", false
				}
				stack = stack[:0]
				word = 0
				writing = !equalTTML(a, b)
			}
			if !writing {
				continue
			}
			state := spanState{lane: Main, word: -1}
			if len(stack) > 0 {
				state = stack[len(stack)-1]
			}
			timed := false
			for _, att := range el.Attr {
				if att.Name.Local == "role" {
					state.lane = ttmlRole(att.Value, state.lane)
				}
				if att.Name.Local == "begin" && parseClock(att.Value) >= 0 {
					timed = true
				}
			}
			switch {
			case name == "p":
				tag := retimeTTML(text, a.Start, a.End, b.Start, b.End)
				if a.Agent != b.Agent {
					tag = editAttr(tag, "ttm:agent", html.EscapeString(b.Agent))
				}
				if a.Part != b.Part {
					tag = editAttr(tag, "ttm:songPart", html.EscapeString(b.Part))
				}
				if a.AgentName != b.AgentName {
					tag = editAttr(tag, "ttm:agentName", html.EscapeString(b.AgentName))
				}
				replace(tag)
			case name == "span" && state.lane == Main && timed:
				if word >= len(a.Words) {
					return "", false
				}
				x, y := a.Words[word], b.Words[word]
				replace(retimeTTML(text, x.Start, x.End, y.Start, y.End))
				state.word = word
				word++
			}
			stack = append(stack, state)
		case xml.CharData:
			if !writing || len(stack) == 0 {
				continue
			}
			st := stack[len(stack)-1]
			oldText, newText := a.Value(st.lane), b.Value(st.lane)
			if st.lane == "backing" {
				oldText, newText = a.Backing, b.Backing
			}
			if st.lane == Main && st.word >= 0 {
				oldText, newText = a.Words[st.word].Text, b.Words[st.word].Text
			}
			v := string(el)
			if oldText == newText || strings.TrimSpace(v) == "" {
				continue
			}
			if v == oldText {
				replace(escapeSpan(newText))
			} else if strings.TrimSpace(v) == strings.TrimSpace(oldText) {
				replace(escapeSpan(strings.Replace(v, strings.TrimSpace(v), strings.TrimSpace(newText), 1)))
			}
		case xml.EndElement:
			if !writing {
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if el.Name.Local == "p" {
				writing = false
			}
		}
	}
	out.WriteString(raw[last:])
	edited := out.String()
	after, err := ttmlCues(edited)
	if err != nil || !slices.EqualFunc(after, s.Cues, equalTTML) {
		return "", false
	}
	return edited, true
}
func (s *Sheet) RebuildsTTML(mode string) bool {
	if s.Source != "TTML" {
		return false
	}
	if mode != "TTML" {
		return true
	}
	_, ok := s.retainedTTML()
	return !ok
}
