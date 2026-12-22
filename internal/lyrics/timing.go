package lyrics

import (
	"cmp"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Line struct {
	Start, End int64
	Text       string
}

var (
	LRCStamp   = regexp.MustCompile(`[\[<](\d{1,5}):([0-5]?\d)(?:[.,:](\d{1,3}))?[\]>]`)
	yWord      = regexp.MustCompile(`\(\d{1,10},\d{1,8},\d+\)`)
	wordHead   = regexp.MustCompile(`\[(\d{1,10}),(\d{1,10})\]`)
	word       = regexp.MustCompile(`\((\d{1,10}),(\d{1,8})(?:,\d+)?\)`)
	kTag       = regexp.MustCompile(`<\d+,\d+,\d+>`)
	clock      = regexp.MustCompile(`(?:\d{1,3}:)?\d{1,3}:\d{2}[\.,]\d{1,3}`)
	ttmlRoot   = regexp.MustCompile(`<(?:[[:alnum:]_.-]+:)?tt(?:\s|>)`)
	ttmlTime   = regexp.MustCompile(`(?i)\s(?:begin|end)\s*=\s*["']([^"']+)["']`)
	xmlTag     = regexp.MustCompile(`<[^>]*>`)
	assTag     = regexp.MustCompile(`\{[^}]*\}`)
	lrcMeta    = regexp.MustCompile(`(?i)^\[(ar|al|ti|by|au|re|ve|offset|length|tool|id|kana|language|hash|sign|total):[^\]]*\]$`)
	lineOffset = regexp.MustCompile(`(?i)\[offset:\s*([+-]?\d+)\]`)
	qrcXML     = regexp.MustCompile(`(?s)LyricContent\s*=\s*"([^"]+)"`)
)

func number(v string) int64 { n, _ := strconv.ParseInt(v, 10, 64); return n }
func stamp(m []string) int64 {
	return stampParts(m[1], m[2], m[3])
}
func stampParts(minutes, seconds, fraction string) int64 {
	return number(minutes)*60000 + number(seconds)*1000 + number((fraction + "000")[:3])
}
func parseClock(v string) int64 {
	v = strings.ReplaceAll(v, ",", ".")
	if strings.HasSuffix(v, "ms") {
		return number(strings.TrimSuffix(v, "ms"))
	}
	parts := strings.Split(strings.TrimSuffix(v, "s"), ":")
	var n float64
	for _, p := range parts {
		f, e := strconv.ParseFloat(p, 64)
		if e != nil {
			return -1
		}
		n = n*60 + f
	}
	return int64(n*1000 + 0.5)
}
func Time(ms int64) string {
	ms = max(ms, 0)
	return fmt.Sprintf("%02d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}
func SubtitleTime(ms int64, vtt bool) string {
	ms = max(ms, 0)
	sep := ","
	if vtt {
		sep = "."
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}
func Detect(text string) string {
	if kind := structuredKind(text); kind != "" && (kind != "Lyrics JSON" || !strings.Contains(text, `"echo.lyrics"`)) {
		return kind
	}
	switch {
	case strings.TrimSpace(text) == "":
		return "空白"
	case strings.HasPrefix(strings.TrimSpace(text), "{") && strings.Contains(text, `"echo.lyrics"`):
		return EchoJSON
	case strings.Contains(text, "<") && ttmlRoot.MatchString(text):
		return "TTML"
	case strings.Contains(text, "LyricContent="):
		return "QRC"
	case strings.Contains(text, "Dialogue:"):
		return "ASS"
	case strings.Contains(text, "WEBVTT"):
		return "VTT"
	case strings.Contains(text, "-->") && clock.MatchString(text):
		return "SRT"
	case wordHead.MatchString(text):
		if kTag.MatchString(text) {
			return "KRC"
		}
		if yWord.MatchString(text) {
			return "YRC"
		}
		if !word.MatchString(text) {
			return "LYL"
		}
		return "QRC"
	case LRCStamp.MatchString(text):
		if strings.Contains(text, "<") && strings.Contains(text, ">") {
			return "增强 LRC"
		}
		return "LRC"
	}
	return "纯文本"
}
func Parse(text string) []Line {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return parseDetected(text, Detect(text))
}

func parseDetected(text, kind string) []Line {
	switch kind {
	case bundleJSON:
		rows, _ := bundleRows(text)
		lines := make([]Line, 0, len(rows))
		for _, c := range rows {
			lines = append(lines, Line{Start: c.Start, End: c.End, Text: c.Text})
		}
		return lines
	case EchoJSON:
		return echoPreview(text)
	case "TTML":
		return parseTTML(text)
	case "QRC":
		if m := qrcXML.FindStringSubmatch(text); m != nil {
			text = html.UnescapeString(m[1])
		}
	case "SRT", "VTT", "ASS", "SUB", "MicroDVD", "LAB", "KSC", "TRC", "LYL", "LYS", "LQE", "SPL", "MPL2", "SAMI", "SBV", "YTT", "Lyrics YAML", "Lyrics JSON", "BCC", "JSON3":
		var result []Line
		for _, l := range structured(kind, text) {
			v := Line{Start: l.at(), Text: l.Text}
			if l.End != nil {
				v.End = *l.End
			}
			result = append(result, v)
		}
		return result
	}
	var lines []Line
	var offset int64
	if m := lineOffset.FindStringSubmatch(text); m != nil {
		offset = number(m[1])
	}
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" || lrcMeta.MatchString(raw) {
			continue
		}
		if p := wordHead.FindStringSubmatch(raw); p != nil {
			v := wordHead.ReplaceAllString(raw, "")
			v = kTag.ReplaceAllString(word.ReplaceAllString(v, ""), "")
			start := number(p[1])
			lines = append(lines, Line{start, start + number(p[2]), v})
			continue
		}
		stamps := LRCStamp.FindAllStringSubmatch(raw, -1)
		if len(stamps) > 0 {
			v := strings.TrimSpace(LRCStamp.ReplaceAllString(raw, ""))
			for i, p := range stamps {
				if p[0][0] == '<' && i != 0 {
					continue
				}
				lines = append(lines, Line{max(0, stamp(p)-offset), 0, v})
			}
		} else if kind == "纯文本" {
			lines = append(lines, Line{-1, 0, raw})
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int { return cmp.Compare(a.Start, b.Start) })
	return lines
}
func parseTTML(text string) []Line {
	cues, err := ttmlCues(text)
	if err != nil {
		return nil
	}
	lines := make([]Line, len(cues))
	for i, c := range cues {
		body := c.Text
		for _, v := range []string{c.Translation, c.Roman} {
			if v != "" {
				body += "\n" + v
			}
		}
		lines[i] = Line{Start: c.Start, End: c.End, Text: body}
	}
	return lines
}

// Shift preserves the original structure, including word timing. KRC word
// offsets are relative to the line and are deliberately left untouched.
func Shift(text string, delta int64) (string, error) {
	shift := func(t int64) int64 { return max(0, t+delta) }
	kind := Detect(text)
	switch kind {
	case EchoJSON:
		return shiftEcho(text, delta)
	case "LRC", "增强 LRC", "SPL", "TRC":
		return LRCStamp.ReplaceAllStringFunc(text, func(s string) string {
			return s[:1] + Time(shift(stamp(LRCStamp.FindStringSubmatch(s)))) + s[len(s)-1:]
		}), nil
	case "YRC", "QRC", "KRC":
		v := wordHead.ReplaceAllStringFunc(text, func(s string) string {
			m := wordHead.FindStringSubmatch(s)
			return fmt.Sprintf("[%d,%s]", shift(number(m[1])), m[2])
		})
		if kind != "KRC" {
			v = word.ReplaceAllStringFunc(v, func(s string) string {
				m := word.FindStringSubmatch(s)
				return "(" + strconv.FormatInt(shift(number(m[1])), 10) + s[1+len(m[1]):]
			})
		}
		return v, nil
	case "VTT", "SRT":
		return shiftSubtitles(text, kind, delta)
	case "ASS":
		rows := strings.Split(text, "\n")
		for i, s := range rows {
			if !strings.HasPrefix(strings.TrimSpace(s), "Dialogue:") {
				continue
			}
			n := 0
			rows[i] = clock.ReplaceAllStringFunc(s, func(old string) string {
				n++
				if n > 2 {
					return old
				}
				return strings.TrimPrefix(centisecondTime(shift(parseClock(old))), "0")
			})
		}
		return strings.Join(rows, "\n"), nil
	case "TTML":
		return shiftTTML(text, delta)
	}
	return shiftStructured(kind, text, delta)
}

func Convert(text, target string) (string, error) {
	if target == "" || target == "原文" {
		return text, nil
	}
	// Use the editable sheet rather than the line-only preview. Otherwise
	// converting one rich format to another silently flattens every word.
	rows, headers, err := readRows(text)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("未识别到歌词行，请使用原文导出")
	}
	if target != "TXT" && target != EchoJSON {
		for _, c := range rows {
			if c.Start < 0 && strings.TrimSpace(c.Text) != "" {
				return "", errors.New("请先为纯文本添加时间戳")
			}
		}
	}
	if target != "TXT" {
		rows = slices.DeleteFunc(rows, func(c Cue) bool { return c.Start < 0 && c.Text == "" })
	}
	if target == EchoJSON {
		return ExportEcho(map[string][]string{Main: {text}}, 0)
	}
	return (&Sheet{Cues: rows, headers: map[string][]string{Main: headers}}).Render(target)
}

// ExportTrack includes matching sidecar timing and translations when the
// selected output can carry them. Source exports always keep the selected
// field intact and conversions of a secondary lane remain independent.
func ExportTrack(tags map[string][]string, duration int64, key, target string) (string, error) {
	if target == EchoJSON {
		return ExportEcho(tags, duration)
	}
	raw := tagValue(tags, key)
	if key != Main || target == "原文" || target == "" || target == "TXT" || target == "LRC" {
		return Convert(raw, target)
	}
	book, err := OpenSheet(tags, duration, Main)
	if err != nil {
		return "", err
	}
	switch target {
	case "TTML", "LQE", "Lyrics JSON", "Lyrics YAML":
		if book.Blocked(Trans) || book.Blocked(Roman) || target != "LQE" && book.Blocked(Kana) {
			return "", errors.New("附加轨未对齐，请先在详细编辑中校正")
		}
	}
	if book.Blocked(Word) {
		return "", errors.New("逐字轨未对齐，请先在详细编辑中校正")
	}
	book.Cues = slices.DeleteFunc(book.Cues, func(c Cue) bool { return c.Start < 0 && c.Text == "" })
	for _, c := range book.Cues {
		if c.Start < 0 {
			return "", errors.New("请先为纯文本添加时间戳")
		}
	}
	return book.Render(target)
}
