package lyrics

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"slices"
	"strings"
)

type spanState struct {
	lane       string
	start, end int64
	word       int
}

func ttmlCues(raw string) ([]Cue, error) {
	d := lyricXML(raw)
	times := defaultTTMLClock()
	var parts []string
	names := map[string]string{}
	alternatives := ttmlAlternatives{}
	var lineID string
	var agent string
	var out []Cue
	var line *Cue
	var stack []spanState
	var primary, translation, roman, kana, bg strings.Builder
	var words []*strings.Builder
	write := func(v string, lineBreak bool) {
		if line == nil || len(stack) == 0 {
			return
		}
		current := stack[len(stack)-1]
		if !lineBreak && strings.Contains(v, "\n") && strings.TrimSpace(v) == "" {
			return
		}
		switch current.lane {
		case Trans:
			translation.WriteString(v)
		case Roman:
			roman.WriteString(v)
		case Kana:
			kana.WriteString(v)
		case "backing":
			bg.WriteString(v)
		default:
			primary.WriteString(v)
			if current.word >= 0 {
				words[current.word].WriteString(v)
			} else if len(words) > 0 && strings.TrimSpace(v) == "" {
				words[len(words)-1].WriteString(v)
			}
		}
	}
	for {
		tok, e := d.Token()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return nil, fmt.Errorf("TTML 第 %d 行附近格式不正确 · %w", len(out)+1, e)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			name := el.Name.Local
			if line == nil {
				switch name {
				case "tt":
					times.configure(el)
				case "translation", "transliteration":
					if err := alternatives.read(d, el); err != nil {
						return nil, err
					}
				case "agent":
					agent = xmlValue(el, "id")
				case "name":
					if agent != "" {
						var v string
						if err := d.DecodeElement(&v, &el); err != nil {
							return nil, err
						}
						if names[agent] == "" {
							names[agent] = strings.TrimSpace(v)
						}
					}
				case "div":
					if len(parts) > 128 {
						return nil, errors.New("TTML 嵌套过深")
					}
					part := xmlValue(el, "song-part", "songPart")
					if part == "" && len(parts) > 0 {
						part = parts[len(parts)-1]
					}
					parts = append(parts, part)
				}
			}
			if name == "p" {
				if line != nil {
					return nil, errors.New("TTML 段落不能嵌套")
				}
				lineID = xmlValue(el, "key")
				if lineID == "" {
					lineID = xmlValue(el, "id")
				}
				line = &Cue{Start: -1}
				if len(parts) > 0 {
					line.Part = parts[len(parts)-1]
				}
				stack = nil
				words = nil
				primary.Reset()
				translation.Reset()
				roman.Reset()
				kana.Reset()
				bg.Reset()
			}
			if line == nil {
				continue
			}
			if len(stack) > 128 {
				return nil, errors.New("TTML 嵌套过深")
			}
			if name == "br" {
				write("\n", true)
			}
			state := spanState{lane: Main, start: -1, word: -1}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				state.lane = parent.lane
				state.word = parent.word
			}
			dur := int64(0)
			for _, a := range el.Attr {
				switch a.Name.Local {
				case "role":
					state.lane = ttmlRole(a.Value, state.lane)
				case "agent":
					if name == "p" {
						line.Agent = a.Value
					}
				case "agentName":
					if name == "p" {
						line.AgentName = a.Value
					}
				case "songPart", "song-part":
					if name == "p" {
						line.Part = a.Value
					}
				case "begin":
					state.start = times.parse(a.Value)
				case "end":
					state.end = times.parse(a.Value)
				case "dur":
					dur = times.parse(a.Value)
				}
			}
			if dur > 0 && state.start >= 0 && state.end == 0 {
				state.end = state.start + dur
			}
			if state.lane == Main {
				if line.Start < 0 {
					line.Start = state.start
				}
				if state.end > 0 {
					line.End = max(line.End, state.end)
				}
				if name == "span" && state.start >= 0 {
					state.word = len(words)
					words = append(words, &strings.Builder{})
					line.Words = append(line.Words, Beat{Start: state.start, End: max(0, state.end)})
				}
			}
			stack = append(stack, state)
		case xml.CharData:
			write(string(el), false)
		case xml.EndElement:
			if line == nil {
				if el.Name.Local == "agent" {
					agent = ""
				}
				if el.Name.Local == "div" && len(parts) > 0 {
					parts = parts[:len(parts)-1]
				}
				continue
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if el.Name.Local == "p" {
				line.AgentName = names[line.Agent]
				line.Text = strings.TrimSpace(primary.String())
				line.Translation = strings.TrimSpace(translation.String())
				line.Roman = strings.TrimSpace(roman.String())
				line.Kana = strings.TrimSpace(kana.String())
				line.Backing = strings.TrimSpace(bg.String())
				if lineID != "" {
					alternatives[lineID].apply(line)
				}
				j := 0
				for i, w := range line.Words {
					w.Text = words[i].String()
					if w.Text != "" {
						line.Words[j] = w
						j++
					}
				}
				line.Words = line.Words[:j]
				if len(line.Words) > 0 {
					line.Words[len(line.Words)-1].Text = strings.TrimRight(line.Words[len(line.Words)-1].Text, " \t\r\n")
					if WordText(line.Words) != line.Text {
						line.Words = retouch(line.Words, line.Text)
					}
				}
				out = append(out, *line)
				line = nil
			}
		}
	}
	return out, nil
}
func xmlValue(el xml.StartElement, keys ...string) string {
	for _, a := range el.Attr {
		if slices.Contains(keys, a.Name.Local) {
			return a.Value
		}
	}
	return ""
}

// Open has already converted the original byte encoding to UTF-8. Keep
// source XML declarations intact, including those from UTF-16 documents.
func lyricXML(raw string) *xml.Decoder {
	d := xml.NewDecoder(strings.NewReader(raw))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d
}
func escapeSpan(v string) string { return strings.ReplaceAll(html.EscapeString(v), "\n", "<br/>") }
func (s *Sheet) ttml() string {
	if text, ok := s.retainedTTML(); ok {
		return text
	}
	var b strings.Builder
	b.WriteString(`<tt xmlns="http://www.w3.org/ns/ttml" xmlns:ttm="http://www.w3.org/ns/ttml#metadata" xmlns:itunes="http://itunes.apple.com/lyric-ttml-extensions">`)
	agents := map[string]string{}
	var ids []string
	for _, c := range s.Cues {
		if c.Agent == "" {
			continue
		}
		if _, ok := agents[c.Agent]; !ok {
			ids = append(ids, c.Agent)
		}
		if agents[c.Agent] == "" {
			agents[c.Agent] = c.AgentName
		}
	}
	if len(ids) > 0 {
		b.WriteString("<head><metadata>")
		for _, id := range ids {
			fmt.Fprintf(&b, `<ttm:agent type="person" xml:id="%s">`, html.EscapeString(id))
			if agents[id] != "" {
				fmt.Fprintf(&b, "<ttm:name>%s</ttm:name>", html.EscapeString(agents[id]))
			}
			b.WriteString("</ttm:agent>")
		}
		b.WriteString("</metadata></head>")
	}
	b.WriteString("<body>")
	for i, c := range s.Cues {
		if i == 0 || c.Part != s.Cues[i-1].Part {
			if i > 0 {
				b.WriteString("</div>")
			}
			b.WriteString("<div")
			if c.Part != "" {
				fmt.Fprintf(&b, ` itunes:song-part="%s"`, html.EscapeString(c.Part))
			}
			b.WriteString(">\n")
		}
		end := s.EndAt(i)
		b.WriteString("<p")
		if c.Start >= 0 {
			fmt.Fprintf(&b, ` begin="%s" end="%s"`, SubtitleTime(c.Start, true), SubtitleTime(end, true))
		}
		if c.Agent != "" {
			fmt.Fprintf(&b, ` ttm:agent="%s"`, html.EscapeString(c.Agent))
		}
		if c.Part != "" {
			fmt.Fprintf(&b, ` ttm:songPart="%s"`, html.EscapeString(c.Part))
		}
		if c.AgentName != "" {
			fmt.Fprintf(&b, ` ttm:agentName="%s"`, html.EscapeString(c.AgentName))
		}
		b.WriteString(">")
		if len(c.Words) == 0 {
			b.WriteString(escapeSpan(c.Text))
		}
		for j, w := range c.Words {
			fmt.Fprintf(&b, `<span begin="%s" end="%s">%s</span>`, SubtitleTime(w.Start, true), SubtitleTime(c.WordEnd(j, end), true), escapeSpan(w.Text))
		}
		for _, v := range [][2]string{{"x-translation", c.Translation}, {"x-roman", c.Roman}, {"x-kana", c.Kana}, {"x-bg", c.Backing}} {
			if v[1] != "" {
				fmt.Fprintf(&b, `<span ttm:role="%s">%s</span>`, v[0], escapeSpan(v[1]))
			}
		}
		b.WriteString("</p>\n")
	}
	b.WriteString("</div></body></tt>")
	return b.String()
}
