package lyrics

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
)

// Keep document keys compatible with the existing .lyrics.json and
// .lyricsfile.yml readers. JSON string literals are valid YAML double-quoted
// scalars, including newlines, quotes and leading punctuation.
type portableLine struct {
	Start       int64          `json:"startMs"`
	End         int64          `json:"endMs"`
	Text        string         `json:"text"`
	Translation string         `json:"translation,omitempty"`
	Roman       string         `json:"romanization,omitempty"`
	Kana        string         `json:"kana,omitempty"`
	Words       []portableLine `json:"words,omitempty"`
}

func (s *Sheet) renderDocument(kind string) (string, error) {
	doc := struct {
		Lines []portableLine `json:"lines"`
	}{}
	var b strings.Builder
	yaml := kind == "Lyrics YAML"
	if yaml {
		b.WriteString("lines:\n")
	}
	write := func(indent string, v portableLine) {
		text, _ := json.Marshal(v.Text)
		fmt.Fprintf(&b, "%s- text: %s\n%s  start_ms: %d\n%s  end_ms: %d\n", indent, text, indent, v.Start, indent, v.End)
	}
	for i, c := range s.Cues {
		if c.Text == "" {
			return "", fmt.Errorf("第 %d 行没有文字", i+1)
		}
		l := portableLine{Start: c.Start, End: s.EndAt(i), Text: c.Text, Translation: c.Translation, Roman: c.Roman, Kana: c.Kana}
		if yaml {
			write("  ", l)
			for _, kv := range [][2]string{{"translation", c.Translation}, {"romanization", c.Roman}, {"kana", c.Kana}} {
				if kv[1] != "" {
					fmt.Fprintf(&b, "    %s: %s\n", kv[0], encoded(kv[1]))
				}
			}
			if len(c.Words) > 0 {
				b.WriteString("    words:\n")
			}
		}
		for j, w := range c.Words {
			v := portableLine{Start: w.Start, End: c.WordEnd(j, l.End), Text: w.Text}
			if yaml {
				write("      ", v)
			} else {
				l.Words = append(l.Words, v)
			}
		}
		if !yaml {
			doc.Lines = append(doc.Lines, l)
		}
	}
	if yaml {
		return strings.TrimSuffix(b.String(), "\n"), nil
	}
	v, e := json.Marshal(doc)
	return string(v), e
}

func (s *Sheet) renderLQE() (string, error) {
	raw, e := s.renderExtra("LYS")
	if e != nil {
		return "", e
	}
	var b strings.Builder
	b.WriteString("[Lyricify Quick Export]\n[lyrics: format@Lyricify Syllable]\n")
	b.WriteString(raw)
	for _, a := range [][2]string{{"translation", Trans}, {"pronunciation", Roman}} {
		var lines strings.Builder
		seen := make(map[int64]bool)
		for i, c := range s.Cues {
			t := c.Value(a[1])
			start := c.Start
			if len(c.Words) > 0 {
				start = c.Words[0].Start
			}
			if seen[start] && t != "" || strings.Contains(t, "\n") || LRCStamp.MatchString(t) {
				return "", fmt.Errorf("第 %d 行的附加轨无法用 LQE 对齐，请导出 ECHO JSON", i+1)
			}
			seen[start] = true
			if t != "" {
				fmt.Fprintf(&lines, "\n[%s]%s", Time(start), t)
			}
		}
		if lines.Len() > 0 {
			fmt.Fprintf(&b, "\n[%s: format@LRC]%s", a[0], lines.String())
		}
	}
	return b.String(), nil
}

func kscLine(c Cue, end int64, i int) (string, error) {
	if strings.ContainsAny(c.Text, "[]\n\r") {
		return "", fmt.Errorf("第 %d 行含 KSC 的分组符号或换行", i+1)
	}
	if len(c.Words) == 0 {
		c.Words = []Beat{{Text: c.Text, Start: c.Start}}
	}
	var text strings.Builder
	lengths := make([]string, len(c.Words))
	for j, w := range c.Words {
		next := end
		if j+1 < len(c.Words) {
			next = c.Words[j+1].Start
		}
		if j == 0 && w.Start != c.Start || next <= w.Start || w.End > next {
			return "", fmt.Errorf("第 %d 行需要从行首开始的连续逐字时间才能导出 KSC", i+1)
		}
		// KSC stores durations only. Include trailing silence in the
		// preceding word so that the next onset remains exact.
		lengths[j] = strconv.FormatInt(next-w.Start, 10)
		text.WriteString("[" + strings.ReplaceAll(w.Text, "'", "''") + "]")
	}
	return fmt.Sprintf("karaoke.add('%s','%s','%s','%s');\n", Time(c.Start), Time(end), text.String(), strings.Join(lengths, ",")), nil
}

func splLine(c Cue, end int64, i int) (string, error) {
	if strings.Contains(c.Text, "\n") || LRCStamp.MatchString(c.Text) || durationTag.MatchString(c.Text) {
		return "", fmt.Errorf("第 %d 行包含 SPL 保留标记或换行", i+1)
	}
	var b strings.Builder
	at := c.Start
	fmt.Fprintf(&b, "[%s]", Time(at))
	if len(c.Words) == 0 {
		b.WriteString(c.Text)
	}
	for j, w := range c.Words {
		to := c.WordEnd(j, end)
		if w.Start < at || to <= w.Start {
			return "", fmt.Errorf("第 %d 行的 SPL 逐字时间重叠", i+1)
		}
		if w.Start != at {
			fmt.Fprintf(&b, "[%s]", Time(w.Start))
		}
		fmt.Fprintf(&b, "%s[%s]", w.Text, Time(to))
		at = to
	}
	if at != end {
		fmt.Fprintf(&b, "[%s]", Time(end))
	}
	b.WriteByte('\n')
	return b.String(), nil
}

func (s *Sheet) renderTimedText() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><timedtext format="3"><body>`)
	for i, c := range s.Cues {
		fmt.Fprintf(&b, `<p t="%d" d="%d">`, c.Start, s.EndAt(i)-c.Start)
		if len(c.Words) == 0 {
			b.WriteString(html.EscapeString(c.Text))
		}
		for _, w := range c.Words {
			fmt.Fprintf(&b, `<s t="%d">%s</s>`, w.Start-c.Start, html.EscapeString(w.Text))
		}
		b.WriteString("</p>\n")
	}
	b.WriteString("</body></timedtext>")
	return b.String()
}
