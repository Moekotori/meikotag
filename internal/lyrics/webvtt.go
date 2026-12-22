package lyrics

import (
	"errors"
	"html"
	"strings"

	"meikotag/internal/lazyregexp"
)

var (
	cueHeader  = lazyregexp.New(`^[ \t]*(` + clock.String() + `)[ \t]*-->[ \t]*(` + clock.String() + `)(?:[ \t].*)?\r?$`)
	inlineTime = lazyregexp.New(`<((?:\d{2,}:)?[0-5]\d:[0-5]\d\.\d{3})>`)
)

// Work only inside cue blocks. Timestamps that occur in notes, CSS, cue
// identifiers or positioning settings are unrelated to the karaoke timeline.
func walkSubtitles(rows []string, fn func(int, int, []string)) {
	for i := 0; i < len(rows); i++ {
		s := strings.TrimSpace(rows[i])
		if s == "NOTE" || strings.HasPrefix(s, "NOTE ") || strings.HasPrefix(s, "NOTE\t") || s == "STYLE" || s == "REGION" {
			for i < len(rows) && strings.TrimSpace(rows[i]) != "" {
				i++
			}
			continue
		}
		times := cueHeader.FindStringSubmatch(rows[i])
		if times == nil {
			continue
		}
		j := i + 1
		for j < len(rows) && strings.TrimSpace(rows[j]) != "" && !cueHeader.MatchString(rows[j]) {
			j++
		}
		fn(i, j, times)
		i = j - 1
	}
}

func subtitleLines(text, kind string) []echoLyric {
	rows := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []echoLyric
	walkSubtitles(rows, func(i, j int, times []string) {
		start, end := parseClock(times[1]), parseClock(times[2])
		if start < 0 || end <= start {
			return
		}
		body := strings.Join(rows[i+1:j], "\n")
		plain := func(s string) string {
			return html.UnescapeString(xmlTag.ReplaceAllString(rawBreak.ReplaceAllString(s, "\n"), ""))
		}
		l := timed(start, end, plain(body))
		if kind == "VTT" {
			prev, pos := start, 0
			valid := true
			marks := inlineTime.FindAllStringSubmatchIndex(body, -1)
			add := func(until int, to int64) {
				if v := plain(body[pos:until]); v != "" {
					if to <= prev {
						valid = false
					}
					l.Words = append(l.Words, echoWord{Time: new(prev), End: new(to), Text: v})
				}
			}
			for _, m := range marks {
				at := parseClock(body[m[2]:m[3]])
				if at < prev || at > end {
					valid = false
					break
				}
				add(m[0], at)
				prev, pos = at, m[1]
			}
			if valid && len(marks) > 0 {
				add(len(body), end)
			}
			if !valid {
				l.Words = nil
			}
		}
		if l.Text != "" {
			lines = append(lines, l)
		}
	})
	return lines
}

func shiftSubtitles(text, kind string, delta int64) (string, error) {
	rows := strings.Split(text, "\n")
	found := false
	shift := func(s string) string { return SubtitleTime(max(0, parseClock(s)+delta), kind == "VTT") }
	walkSubtitles(rows, func(i, j int, times []string) {
		found = true
		m := cueHeader.FindStringSubmatchIndex(rows[i])
		s := rows[i]
		rows[i] = s[:m[2]] + shift(times[1]) + s[m[3]:m[4]] + shift(times[2]) + s[m[5]:]
		if kind == "VTT" {
			for k := i + 1; k < j; k++ {
				rows[k] = inlineTime.ReplaceAllStringFunc(rows[k], func(t string) string { return "<" + shift(t[1:len(t)-1]) + ">" })
			}
		}
	})
	if !found {
		return text, errors.New("未找到字幕时间轴，已保留原文")
	}
	return strings.Join(rows, "\n"), nil
}

func vttWords(c Cue, end int64) (string, error) {
	var b strings.Builder
	at := c.Start
	for j, w := range c.Words {
		to := c.WordEnd(j, end)
		if w.Start < at || w.Start >= end || to <= w.Start || to > end {
			return "", errors.New("WebVTT 逐字时间需要递增且不能重叠")
		}
		if w.Start > at {
			b.WriteString("<" + SubtitleTime(w.Start, true) + ">")
		}
		b.WriteString(html.EscapeString(w.Text))
		at = w.Start
		if to < end && (j+1 == len(c.Words) || to != c.Words[j+1].Start) {
			b.WriteString("<" + SubtitleTime(to, true) + ">")
			at = to
		}
	}
	return b.String(), nil
}
