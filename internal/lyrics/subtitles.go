package lyrics

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"meikotag/internal/lazyregexp"
)

var (
	labRow     = lazyregexp.New(`(?m)^(\d{1,7}(?:\.\d{1,9})?)[ \t]+(\d{1,7}(?:\.\d{1,9})?)[ \t]+([^\r\n]+)`)
	subBreak   = lazyregexp.New(`(?i)\[br\]`)
	assKaraoke = lazyregexp.New(`\\(?:kf|ko|K|k)\s*(\d{1,8})`)
	assEscapes = strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, "\u00a0")
)

func isLabelTrack(head string) bool {
	if len(head) == 0 || head[0] < '0' || head[0] > '9' {
		return false
	}
	row, _, _ := strings.Cut(head, "\n")
	m := labRow.FindStringSubmatch(row)
	return m != nil && (strings.Contains(row, "\t") || strings.Contains(m[1], ".") && strings.Contains(m[2], "."))
}

func centisecondTime(t int64) string {
	v := SubtitleTime((t+5)/10*10, true)
	return v[:len(v)-1]
}

// Karaoke durations advance even on an empty syllable (a pause). Style
// overrides alone don't start a new word. Keep the plain text when timing
// is incomplete instead of returning an inconsistent editable word track.
func assLines(text string) []echoLyric {
	var lines []echoLyric
	for row := range strings.SplitSeq(text, "\n") {
		row = strings.TrimSpace(row)
		if !strings.HasPrefix(row, "Dialogue:") {
			continue
		}
		f := strings.SplitN(row, ",", 10)
		if len(f) != 10 {
			continue
		}
		start, end := parseClock(strings.TrimSpace(f[1])), parseClock(strings.TrimSpace(f[2]))
		if start < 0 || end <= start {
			continue
		}
		body := f[9]
		l := timed(start, end, assEscapes.Replace(assTag.ReplaceAllString(body, "")))
		at, pos := start, 0
		var dur int64
		var part strings.Builder
		complete := true
		flush := func() {
			if part.Len() != 0 {
				if dur <= 0 || at+dur > end {
					complete = false
				}
				l.Words = append(l.Words, echoWord{Time: new(at), End: new(at + dur), Text: part.String()})
				part.Reset()
			}
			at += dur
		}
		for _, idx := range assTag.FindAllStringIndex(body, -1) {
			part.WriteString(assEscapes.Replace(body[pos:idx[0]]))
			for _, m := range assKaraoke.FindAllStringSubmatch(body[idx[0]:idx[1]], -1) {
				flush()
				dur = number(m[1]) * 10
			}
			pos = idx[1]
		}
		part.WriteString(assEscapes.Replace(body[pos:]))
		flush()
		if !complete {
			l.Words = nil
		}
		lines = append(lines, l)
	}
	slices.SortStableFunc(lines, func(a, b echoLyric) int { return cmp.Compare(a.at(), b.at()) })
	return lines
}

const assHeader = `[Script Info]
ScriptType: v4.00+
PlayResX: 1280
PlayResY: 720

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,42,&H00FFFFFF,&H00808080,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2,0,2,24,24,38,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
`

func assDialogue(b *strings.Builder, c Cue, end int64, i int) error {
	if strings.ContainsAny(c.Text, "{}") || strings.Contains(c.Text, `\N`) || strings.Contains(c.Text, `\n`) || strings.Contains(c.Text, `\h`) {
		return fmt.Errorf("第 %d 行包含 ASS 保留符号，请先调整原文", i+1)
	}
	if (end+5)/10 <= (c.Start+5)/10 || end >= 36_000_000 {
		return fmt.Errorf("第 %d 行时间超出 ASS 范围或不足 0.01 秒", i+1)
	}
	fmt.Fprintf(b, "Dialogue: 0,%s,%s,Default,,0,0,0,,", centisecondTime(c.Start)[1:], centisecondTime(end)[1:])
	if len(c.Words) == 0 {
		b.WriteString(strings.ReplaceAll(c.Text, "\n", `\N`))
	}
	at := (c.Start + 5) / 10
	for j, w := range c.Words {
		from, to := (w.Start+5)/10, (c.WordEnd(j, end)+5)/10
		if from < at || to <= from {
			return fmt.Errorf("第 %d 行逐字重叠或不足 ASS 精度", i+1)
		}
		if from > at {
			fmt.Fprintf(b, `{\k%d}`, from-at)
		}
		fmt.Fprintf(b, `{\kf%d}%s`, to-from, strings.ReplaceAll(w.Text, "\n", `\N`))
		at = to
	}
	b.WriteByte('\n')
	return nil
}
