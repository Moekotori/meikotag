package lyrics

import (
	"cmp"
	"encoding/xml"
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
	LRCStamp   = regexp.MustCompile(`[\[<](\d{1,5}):([0-5]?\d)(?:[.:](\d{1,3}))?[\]>]`)
	wordHead   = regexp.MustCompile(`\[(\d{1,10}),(\d{1,10})\]`)
	word       = regexp.MustCompile(`\((\d{1,10}),(\d{1,8})(?:,\d+)?\)`)
	kTag       = regexp.MustCompile(`<\d+,\d+,\d+>`)
	clock      = regexp.MustCompile(`(?:\d{1,3}:)?\d{1,3}:\d{2}[\.,]\d{1,3}`)
	ttmlTime   = regexp.MustCompile(`(?i)\b(?:begin|end)\s*=\s*["']([^"']+)["']`)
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
	case strings.Contains(text, "<tt ") || strings.Contains(text, "<tt>") || strings.Contains(text, "<tt:tt"):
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
		if strings.Contains(text, ",0)") {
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
	case EchoJSON:
		return echoPreview(text)
	case "TTML":
		return parseTTML(text)
	case "VTT", "SRT":
		return parseSRT(text)
	case "QRC":
		if m := qrcXML.FindStringSubmatch(text); m != nil {
			text = html.UnescapeString(m[1])
		}
	case "KSC", "TRC", "LYL", "LYS", "LQE", "SPL", "MPL2", "SAMI", "SBV", "YTT", "Lyrics YAML", "Lyrics JSON", "BCC", "JSON3":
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
		if kind == "ASS" {
			if strings.HasPrefix(raw, "Dialogue:") {
				f := strings.SplitN(raw, ",", 10)
				if len(f) != 10 {
					continue
				}
				lines = append(lines, Line{parseClock(f[1]), parseClock(f[2]), strings.ReplaceAll(assTag.ReplaceAllString(f[9], ""), `\N`, "\n")})
			}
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
	var out []Line
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = false
	var line *Line
	var b strings.Builder
	for {
		tok, e := d.Token()
		if e != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "p" {
				line = &Line{Start: -1}
				b.Reset()
			}
			if line == nil {
				continue
			}
			if t.Name.Local == "br" {
				b.WriteByte('\n')
			}
			for _, a := range t.Attr {
				if a.Name.Local == "begin" && (t.Name.Local == "p" || line.Start < 0) {
					line.Start = parseClock(a.Value)
				}
				if a.Name.Local == "end" {
					line.End = max(line.End, parseClock(a.Value))
				}
			}
		case xml.CharData:
			if line != nil {
				b.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == "p" && line != nil {
				line.Text = strings.TrimSpace(b.String())
				out = append(out, *line)
				line = nil
			}
		}
	}
	return out
}
func parseSRT(text string) []Line {
	var lines []Line
	rows := strings.Split(text, "\n")
	for i := 0; i < len(rows); i++ {
		if !strings.Contains(rows[i], "-->") {
			continue
		}
		times := clock.FindAllString(rows[i], 2)
		if len(times) != 2 {
			continue
		}
		var content []string
		for i++; i < len(rows) && strings.TrimSpace(rows[i]) != ""; i++ {
			content = append(content, rows[i])
		}
		lines = append(lines, Line{parseClock(times[0]), parseClock(times[1]), html.UnescapeString(xmlTag.ReplaceAllString(strings.Join(content, "\n"), ""))})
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
	case "VTT", "SRT", "ASS":
		rows := strings.Split(text, "\n")
		for i, s := range rows {
			if !strings.Contains(s, "-->") && !strings.HasPrefix(s, "Dialogue:") {
				continue
			}
			n := 0
			rows[i] = clock.ReplaceAllStringFunc(s, func(old string) string {
				n++
				if n > 2 {
					return old
				}
				v := SubtitleTime(shift(parseClock(old)), kind != "SRT")
				if kind == "ASS" {
					return strings.TrimPrefix(v[:len(v)-1], "0")
				}
				return v
			})
		}
		return strings.Join(rows, "\n"), nil
	case "TTML":
		valid := true
		out := ttmlTime.ReplaceAllStringFunc(text, func(s string) string {
			v := ttmlTime.FindStringSubmatch(s)[1]
			ms := parseClock(v)
			if ms < 0 {
				valid = false
				return s
			}
			return strings.Replace(s, v, SubtitleTime(shift(ms), true), 1)
		})
		if !valid {
			return text, errors.New("时间格式不支持整体偏移，已保留原文")
		}
		return out, nil
	}
	return shiftStructured(kind, text, delta)
}

func Convert(text, target string) (string, error) {
	if target == "" || target == "原文" {
		return text, nil
	}
	lines := Parse(text)
	if len(lines) == 0 {
		return "", errors.New("未识别到歌词行，请使用原文导出")
	}
	var b strings.Builder
	if target == "VTT" {
		b.WriteString("WEBVTT\n\n")
	}
	if target == "TTML" {
		b.WriteString(`<tt xmlns="http://www.w3.org/ns/ttml"><body><div>` + "\n")
	}
	for i, l := range lines {
		if target != "TXT" && l.Start < 0 {
			return "", errors.New("请先为纯文本添加时间戳")
		}
		end := l.End
		if end <= l.Start {
			end = l.Start + 4000
			if i+1 < len(lines) && lines[i+1].Start > l.Start {
				end = lines[i+1].Start
			}
		}
		switch target {
		case "TXT":
			b.WriteString(l.Text + "\n")
		case "LRC":
			fmt.Fprintf(&b, "[%s]%s\n", Time(l.Start), strings.ReplaceAll(l.Text, "\n", " / "))
		case "SRT", "VTT":
			if target == "SRT" {
				fmt.Fprintf(&b, "%d\n", i+1)
			}
			fmt.Fprintf(&b, "%s --> %s\n%s\n\n", SubtitleTime(l.Start, target == "VTT"), SubtitleTime(end, target == "VTT"), l.Text)
		case "TTML":
			fmt.Fprintf(&b, `<p begin="%s" end="%s">%s</p>`+"\n", SubtitleTime(l.Start, true), SubtitleTime(end, true), strings.ReplaceAll(html.EscapeString(l.Text), "\n", "<br/>"))
		default:
			return "", errors.New("未知目标格式")
		}
	}
	if target == "TTML" {
		b.WriteString("</div></body></tt>")
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}
