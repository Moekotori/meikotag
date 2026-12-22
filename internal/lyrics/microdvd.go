package lyrics

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"meikotag/internal/lazyregexp"
)

var frameRow = lazyregexp.New(`(?m)^[ \t]*\{(\d{1,10})\}\{(\d{0,10})\}([^\r\n]*)`)
var frameStyle = lazyregexp.New(`(?i)\{[ycfsoph]:[^}]*\}`)

// An explicit rate takes precedence. For legacy files without a rate use
// the conventional 23.976 fps fallback. Preserve the header on time shifts.
func microRate(raw string) (float64, bool) {
	if m := frameRow.FindStringSubmatch(raw); m != nil && number(m[1]) <= 1 && (m[2] == "" || m[2] == m[1]) {
		f, e := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(m[3]), ",", "."), 64)
		if e == nil && f > 3 && f < 100 {
			return f, true
		}
	}
	return 23.976, false
}
func microLines(raw string) []echoLyric {
	rate, header := microRate(raw)
	var lines []echoLyric
	ms := func(s string) int64 { return int64(math.Round(float64(number(s)) * 1000 / rate)) }
	for i, m := range frameRow.FindAllStringSubmatch(raw, -1) {
		if header && i == 0 {
			continue
		}
		t := strings.ReplaceAll(frameStyle.ReplaceAllString(m[3], ""), "|", "\n")
		if t != "" {
			lines = append(lines, timed(ms(m[1]), ms(m[2]), t))
		}
	}
	return lines
}
func shiftFrames(raw string, delta int64) (string, error) {
	rate, header := microRate(raw)
	add := int64(math.Round(float64(delta) * rate / 1000))
	if delta != 0 && add == 0 {
		return raw, errors.New("调整量不足半帧，无法移动 MicroDVD 时间")
	}
	shift := func(s string) string { return strconv.FormatInt(max(0, number(s)+add), 10) }
	return frameRow.ReplaceAllStringFunc(raw, func(row string) string {
		if header {
			header = false
			return row
		}
		m := frameRow.FindStringSubmatchIndex(row)
		end := row[m[4]:m[5]]
		if end != "" {
			end = shift(end)
		}
		return row[:m[2]] + shift(row[m[2]:m[3]]) + row[m[3]:m[4]] + end + row[m[5]:]
	}), nil
}

func (s *Sheet) renderMicroDVD() (string, error) {
	var b strings.Builder
	b.WriteString("{1}{1}30.000")
	frame := func(ms int64) int64 { return (ms*30 + 500) / 1000 }
	for i, c := range s.Cues {
		start, end := frame(c.Start), frame(s.EndAt(i))
		if start >= end || c.Text == "" || strings.Contains(c.Text, "|") || frameStyle.MatchString(c.Text) {
			return "", fmt.Errorf("第 %d 行时间不足一帧、文字为空或包含 MicroDVD 标记", i+1)
		}
		fmt.Fprintf(&b, "\n{%d}{%d}%s", start, end, strings.ReplaceAll(c.Text, "\n", "|"))
	}
	return b.String(), nil
}
