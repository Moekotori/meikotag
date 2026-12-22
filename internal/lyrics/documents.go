package lyrics

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Keys used by the text-based .lyrics.json and .lyricsfile.yml formats.
type documentCue struct {
	Start, End *int64
	Text       string
	Words      []documentCue
}

func (c documentCue) render() (echoLyric, bool) {
	l := echoLyric{Time: c.Start, End: c.End}
	for _, w := range c.Words {
		if w.Start == nil || w.Text == "" {
			continue
		}
		if l.Time == nil {
			l.Time = w.Start
		}
		l.Words = append(l.Words, echoWord{Time: w.Start, End: w.End, Text: w.Text})
		l.Text += w.Text
	}
	if l.End == nil && len(l.Words) > 0 {
		l.End = l.Words[len(l.Words)-1].End
	}
	if c.Text != "" {
		l.Text = c.Text
	}
	return l, l.Time != nil && l.Text != ""
}
func jsonCue(r map[string]json.RawMessage, children bool) documentCue {
	timeOf := func(keys ...string) *int64 {
		for _, k := range keys {
			var v float64
			if b := r[k]; len(b) > 0 && string(b) != "null" && json.Unmarshal(b, &v) == nil && v >= 0 && v < 1e12 {
				ms := int64(v + .5)
				return &ms
			}
		}
		return nil
	}
	c := documentCue{Start: timeOf("timeMs", "startMs", "startTimeMs", "start_ms", "time_ms"), End: timeOf("endMs", "endTimeMs", "end_ms")}
	_ = json.Unmarshal(r["text"], &c.Text)
	if children {
		var words []map[string]json.RawMessage
		if json.Unmarshal(r["words"], &words) == nil {
			for _, w := range words {
				c.Words = append(c.Words, jsonCue(w, false))
			}
		}
	}
	return c
}
func jsonLines(kind, text string) []echoLyric {
	if len(text) > MaxBytes {
		return nil
	}
	var doc struct {
		Events []struct {
			TStartMs, DDurationMs int64
			Segs                  []struct {
				Utf8      string
				TOffsetMs int64
			}
		}
		Body []struct {
			From, To float64
			Content  string
		}
		Lines []map[string]json.RawMessage
	}
	if json.Unmarshal([]byte(text), &doc) != nil {
		return nil
	}
	var lines []echoLyric
	switch kind {
	case "JSON3":
		for _, event := range doc.Events {
			start := event.TStartMs
			l := timed(start, start+event.DDurationMs, "")
			for _, seg := range event.Segs {
				l.syllable(start+seg.TOffsetMs, 0, seg.Utf8)
			}
			if strings.TrimSpace(l.Text) != "" {
				lines = append(lines, l)
			}
		}
	case "BCC":
		for _, b := range doc.Body {
			if b.Content != "" {
				lines = append(lines, timed(int64(b.From*1000+.5), int64(b.To*1000+.5), b.Content))
			}
		}
	case "Lyrics JSON":
		for _, r := range doc.Lines {
			if l, ok := jsonCue(r, true).render(); ok {
				lines = append(lines, l)
			}
		}
	}
	return lines
}

// Handle just the indentation-based lyricsfile schema. Keep anchors,
// custom tags and any unknown fields in the original editor text.
func yamlLines(text string) []echoLyric {
	var out []echoLyric
	var current *documentCue
	var child *documentCue
	lineIndent, wordIndent := -1, -1
	flush := func() {
		if current != nil {
			if l, ok := current.render(); ok {
				out = append(out, l)
			}
		}
	}
	inLines := false
	for _, row := range strings.Split(text, "\n") {
		s := strings.TrimSpace(row)
		if s == "lines:" {
			inLines = true
			continue
		}
		if !inLines || s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		indent := len(row) - len(strings.TrimLeft(row, " "))
		if strings.HasPrefix(s, "- ") {
			s = strings.TrimSpace(s[2:])
			if lineIndent < 0 || indent == lineIndent {
				flush()
				current = &documentCue{}
				lineIndent, wordIndent = indent, -1
				child = nil
			} else if indent > lineIndent && current != nil {
				current.Words = append(current.Words, documentCue{})
				child = &current.Words[len(current.Words)-1]
				wordIndent = indent
			}
		} else if indent < lineIndent {
			break
		} else if indent <= wordIndent {
			child = nil
		}
		c := current
		if child != nil {
			c = child
		}
		if c == nil {
			continue
		}
		k, v, ok := strings.Cut(s, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "text":
			if len(v) > 1 && v[0] == '\'' && v[len(v)-1] == '\'' {
				v = strings.ReplaceAll(v[1:len(v)-1], "''", "'")
			} else if q, e := strconv.Unquote(v); e == nil {
				v = q
			}
			c.Text = v
		case "start_ms", "end_ms":
			n, e := strconv.ParseInt(v, 10, 64)
			if e == nil && n >= 0 && n < 1e12 {
				if k == "start_ms" {
					c.Start = &n
				} else {
					c.End = &n
				}
			}
		}
	}
	flush()
	return out
}
