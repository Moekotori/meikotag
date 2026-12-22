package lyrics

import (
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"
)

// Explicit exports only. These formats don't carry every track and shouldn't
// become the automatic save format for an edited multilingual document.
var extraFormats = []string{
	"TRC", "SPL", "KSC", "LYS", "LYL", "LQE",
	"ASS", "SBV", "SUB", "MicroDVD", "SAMI", "MPL2", "YTT", "BCC", "JSON3",
	"Lyrics JSON", "Lyrics YAML", "LAB",
}
var labText = strings.NewReplacer("\n", " ", "\t", " ")

func ExtraFormats() []string       { return slices.Clone(extraFormats) }
func extraFormat(mode string) bool { return slices.Contains(extraFormats, mode) }

func (s *Sheet) renderExtra(mode string) (string, error) {
	var b strings.Builder
	switch mode {
	case "ASS":
		b.WriteString(assHeader)
	case "SUB":
		b.WriteString("[INFORMATION]\n[END INFORMATION]\n[SUBTITLE]\n")
	case "SAMI":
		b.WriteString("<SAMI>\n<BODY>\n")
	case "MicroDVD":
		return s.renderMicroDVD()
	case "Lyrics JSON", "Lyrics YAML":
		return s.renderDocument(mode)
	case "LQE":
		return s.renderLQE()
	case "YTT":
		return s.renderTimedText(), nil
	case "BCC", "JSON3":
		return s.renderCaptionJSON(mode)
	}
	for i, c := range s.Cues {
		end := s.EndAt(i)
		if strings.TrimSpace(c.Text) == "" {
			return "", fmt.Errorf("第 %d 行为空，请先补充或删除", i+1)
		}
		switch mode {
		case "SPL", "KSC":
			render := splLine
			if mode == "KSC" {
				render = kscLine
			}
			line, err := render(c, end, i)
			if err != nil {
				return "", err
			}
			b.WriteString(line)
		case "MPL2":
			from, to := (c.Start+50)/100, (end+50)/100
			if from >= to || strings.Contains(c.Text, "|") {
				return "", fmt.Errorf("第 %d 行时间不足 MPL2 精度或包含 | 分隔符", i+1)
			}
			fmt.Fprintf(&b, "[%d][%d]%s\n", from, to, strings.ReplaceAll(c.Text, "\n", "|"))
		case "SAMI":
			if i+1 < len(s.Cues) && end > s.Cues[i+1].Start {
				return "", fmt.Errorf("第 %d 行与下一行重叠，SAMI 无法表示", i+1)
			}
			fmt.Fprintf(&b, "<SYNC Start=%d><P>%s\n", c.Start, strings.ReplaceAll(html.EscapeString(c.Text), "\n", "<br>"))
			if i+1 == len(s.Cues) || end < s.Cues[i+1].Start {
				fmt.Fprintf(&b, "<SYNC Start=%d><P>&nbsp;\n", end)
			}
		case "ASS":
			if err := assDialogue(&b, c, end, i); err != nil {
				return "", err
			}
		case "SBV":
			fmt.Fprintf(&b, "%s,%s\n%s\n\n", SubtitleTime(c.Start, true), SubtitleTime(end, true), html.EscapeString(c.Text))
		case "SUB":
			if (c.Start+5)/10 >= (end+5)/10 || subBreak.MatchString(c.Text) {
				return "", fmt.Errorf("第 %d 行时间不足 SUB 精度或包含 [br] 标记", i+1)
			}
			fmt.Fprintf(&b, "%s,%s\n%s\n\n", centisecondTime(c.Start), centisecondTime(end), strings.ReplaceAll(html.EscapeString(c.Text), "\n", "[br]"))
		case "LAB":
			fmt.Fprintf(&b, "%.6f\t%.6f\t%s\n", float64(c.Start)/1000, float64(end)/1000, labText.Replace(c.Text))
		case "LYL":
			if strings.Contains(c.Text, "|") || word.MatchString(c.Text) || kTag.MatchString(c.Text) {
				return "", fmt.Errorf("第 %d 行含 LYL 分隔符或逐字标记，请先调整原文", i+1)
			}
			fmt.Fprintf(&b, "[%d,%d]%s\n", c.Start, end, strings.ReplaceAll(c.Text, "\n", "|"))
		case "LYS", "TRC":
			if strings.Contains(c.Text, "\n") || mode == "LYS" && word.MatchString(c.Text) || mode == "TRC" && durationTag.MatchString(c.Text) {
				return "", fmt.Errorf("第 %d 行含换行或 %s 保留标记", i+1, mode)
			}
			if mode == "LYS" {
				role := "0"
				if c.Agent == "v1" || c.Agent == "v2" {
					role = c.Agent[1:]
				}
				fmt.Fprintf(&b, "[%s]", role)
			} else {
				fmt.Fprintf(&b, "[%s]", Time(c.Start))
			}
			if len(c.Words) == 0 {
				c.Words = []Beat{{Text: c.Text, Start: c.Start, End: end}}
			}
			at := c.Start
			for j, w := range c.Words {
				to := c.WordEnd(j, end)
				if to < w.Start || to-w.Start > 99999999 || mode == "TRC" && w.Start-at > 99999999 {
					return "", fmt.Errorf("第 %d 行逐字时间超出 %s 范围", i+1, mode)
				}
				if mode == "LYS" {
					fmt.Fprintf(&b, "%s(%d,%d)", w.Text, w.Start, to-w.Start)
				} else {
					if w.Start < at {
						return "", fmt.Errorf("第 %d 行逐字重叠，TRC 无法表示", i+1)
					}
					if w.Start > at {
						fmt.Fprintf(&b, "<%d>", w.Start-at)
					}
					fmt.Fprintf(&b, "<%d>%s", to-w.Start, w.Text)
					at = to
				}
			}
			if mode == "TRC" && at < end {
				if end-at > 99999999 {
					return "", fmt.Errorf("第 %d 行行尾超出 TRC 范围", i+1)
				}
				fmt.Fprintf(&b, "<%d>", end-at)
			}
			b.WriteByte('\n')
			if mode == "LYS" && c.Backing != "" {
				if strings.Contains(c.Backing, "\n") || word.MatchString(c.Backing) || end-c.Start > 99999999 {
					return "", fmt.Errorf("第 %d 行的和声无法用 LYS 表示", i+1)
				}
				fmt.Fprintf(&b, "[6]%s(%d,%d)\n", c.Backing, c.Start, end-c.Start)
			}
		}
	}
	if mode == "SAMI" {
		b.WriteString("</BODY>\n</SAMI>")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

type bccLine struct {
	From     float64 `json:"from"`
	To       float64 `json:"to"`
	Location int     `json:"location"`
	Content  string  `json:"content"`
}
type captionSegment struct {
	Utf8      string `json:"utf8"`
	TOffsetMs int64  `json:"tOffsetMs,omitempty"`
}
type captionEvent struct {
	TStartMs    int64            `json:"tStartMs"`
	DDurationMs int64            `json:"dDurationMs"`
	Segs        []captionSegment `json:"segs"`
}

func (s *Sheet) renderCaptionJSON(mode string) (string, error) {
	var body []bccLine
	var events []captionEvent
	for i, c := range s.Cues {
		end := s.EndAt(i)
		if strings.TrimSpace(c.Text) == "" {
			return "", fmt.Errorf("第 %d 行为空，请先补充或删除", i+1)
		}
		if mode == "BCC" {
			body = append(body, bccLine{float64(c.Start) / 1000, float64(end) / 1000, 2, c.Text})
			continue
		}
		event := captionEvent{TStartMs: c.Start, DDurationMs: end - c.Start}
		for _, w := range c.Words {
			event.Segs = append(event.Segs, captionSegment{w.Text, w.Start - c.Start})
		}
		if len(event.Segs) == 0 {
			event.Segs = []captionSegment{{Utf8: c.Text}}
		}
		events = append(events, event)
	}
	doc := map[string]any{"wireMagic": "pb3", "events": events}
	if mode == "BCC" {
		doc = map[string]any{"font_size": 0.4, "font_color": "#FFFFFF", "background_alpha": 0.5, "background_color": "#000000", "Stroke": "none", "body": body}
	}
	out, err := json.Marshal(doc)
	return string(out), err
}
