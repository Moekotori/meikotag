package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// The text is always the editable source. Parsing builds a temporary timeline
// for preview and ECHO export, without discarding the source's private fields.
var (
	kscRow       = regexp.MustCompile(`(?im)^\s*karaoke\.add\(\s*'([\d:.]+)'\s*,\s*'([\d:.]+)'\s*,\s*'((?:''|[^'])*)'\s*,\s*'([\d, ]+)'\s*\)`)
	groupedChar  = regexp.MustCompile(`\[[^\[\]]+\]|.`)
	role         = regexp.MustCompile(`(?m)^\[([0-8])\]`)
	durationTag  = regexp.MustCompile(`<(\d{1,8})>`)
	syllableMark = regexp.MustCompile(`\d\][^\r\n\[]+\[\d{1,4}:\d`)
	shortPair    = regexp.MustCompile(`(?m)^\[(\d{1,8})\]\[(\d{1,8})\]`)
	syncTag      = regexp.MustCompile(`(?i)<sync\b[^>]*\bstart\s*=\s*["']?(\d+)[^>]*>`)
	sbvRow       = regexp.MustCompile(`(?m)^(\d{1,3}:\d\d:\d\d\.\d{1,3}),(\d{1,3}:\d\d:\d\d\.\d{1,3})[ \t]*$`)
	subText      = regexp.MustCompile(`(?is)<(text|p)\b([^>]*)>(.*?)</(?:text|p)>`)
	subAttr      = regexp.MustCompile(`(?i)\b(start|dur|t|d)=["']([\d.]+)["']`)
	subWord      = regexp.MustCompile(`(?is)<s\b([^>]*)>(.*?)</s>`)
	subHead      = regexp.MustCompile(`(?is)<(?:text|p)\b[^>]*>`)
	rawBreak     = regexp.MustCompile(`(?i)<br\s*/?>`)
	jsonNumber   = regexp.MustCompile(`"(from|to|tStartMs|startMs|endMs|startTimeMs|endTimeMs|timeMs|start_ms|time_ms|end_ms)"\s*:\s*(\d+(?:\.\d+)?)`)
	yamlNumber   = regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]+)?(?:start_ms|end_ms):[ \t]*(\d+)`)
	quickSection = regexp.MustCompile(`(?im)^\[(lyrics|translation|pronunciation):\s*format@([^\]\n,]+)[^\]\n]*\]`)
)

func structuredKind(text string) string {
	head := strings.TrimSpace(text)
	if len(head) > 4096 {
		head = head[:4096]
	}
	switch {
	case strings.HasPrefix(head, "[") && strings.Contains(strings.ToUpper(head), "[SUBTITLE]") && sbvRow.MatchString(text):
		return "SUB"
	case isLabelTrack(head):
		return "LAB"
	case strings.HasPrefix(head, "{"):
		if frameRow.MatchString(head) {
			return "MicroDVD"
		}
		if strings.Contains(head, `"events"`) && strings.Contains(text, `"tStartMs"`) {
			return "JSON3"
		}
		if strings.Contains(head, `"body"`) && strings.Contains(text, `"from"`) {
			return "BCC"
		}
		if strings.Contains(head, `"lines"`) && (strings.Contains(text, `"startMs"`) || strings.Contains(text, `"start_ms"`) || strings.Contains(text, `"timeMs"`) || strings.Contains(text, `"startTimeMs"`)) {
			return "Lyrics JSON"
		}
	case strings.HasPrefix(head, "<"):
		if strings.Contains(head, "<timedtext") || strings.Contains(head, "<transcript") {
			return "YTT"
		}
		if syncTag.MatchString(head) {
			return "SAMI"
		}
	case strings.Contains(head, "[Lyricify Quick Export]"):
		return "LQE"
	case strings.Contains(head, "lines:") && strings.Contains(head, "start_ms:"):
		return "Lyrics YAML"
	case strings.Contains(head, "karaoke.") && kscRow.MatchString(head):
		return "KSC"
	case strings.HasPrefix(head, "["):
		if shortPair.MatchString(head) {
			return "MPL2"
		}
		if role.MatchString(head) && word.MatchString(head) {
			return "LYS"
		}
		if durationTag.MatchString(head) && LRCStamp.MatchString(head) {
			return "TRC"
		}
		if syllableMark.MatchString(head) && LRCStamp.MatchString(head) {
			return "SPL"
		}
	}
	if len(head) > 0 && head[0] >= '0' && head[0] <= '9' && sbvRow.MatchString(head) {
		if subBreak.MatchString(head) {
			return "SUB"
		}
		return "SBV"
	}
	return ""
}

func timed(start, end int64, body string) echoLyric {
	l := echoLyric{Time: &start, Text: body}
	if end > start {
		l.End = &end
	}
	return l
}
func (l *echoLyric) syllable(start, end int64, body string) {
	if body == "" {
		return
	}
	w := echoWord{Time: &start, Text: body}
	if end > start {
		w.End = &end
	}
	l.Words = append(l.Words, w)
	l.Text += body
}

func structured(kind, text string) []echoLyric {
	var lines []echoLyric
	switch kind {
	case "MicroDVD":
		return microLines(text)
	case "VTT", "SRT":
		return subtitleLines(text, kind)
	case "ASS":
		return assLines(text)
	case "LAB":
		for _, m := range labRow.FindAllStringSubmatch(text, -1) {
			start, end := parseClock(m[1]), parseClock(m[2])
			if end >= start {
				lines = append(lines, timed(start, end, m[3]))
			}
		}
	case "KSC":
		for _, m := range kscRow.FindAllStringSubmatch(text, -1) {
			start, end := parseClock(m[1]), parseClock(m[2])
			if start < 0 || end <= start {
				continue
			}
			l := timed(start, end, "")
			parts := groupedChar.FindAllString(strings.ReplaceAll(m[3], "''", "'"), -1)
			lengths := strings.Split(m[4], ",")
			for i, p := range parts {
				p = strings.TrimSuffix(strings.TrimPrefix(p, "["), "]")
				if len(lengths) != len(parts) {
					l.Text += p
					continue
				}
				next := min(end, start+number(strings.TrimSpace(lengths[i])))
				l.syllable(start, next, p)
				start = next
			}
			lines = append(lines, l)
		}
	case "LQE":
		matches := quickSection.FindAllStringSubmatchIndex(text, -1)
		for i, m := range matches {
			end := len(text)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			section := strings.TrimSpace(text[m[1]:end])
			switch strings.ToLower(text[m[2]:m[3]]) {
			case "lyrics":
				switch strings.ToLower(text[m[4]:m[5]]) {
				case "lyricify syllable":
					lines = structured("LYS", section)
				case "lyricify lines":
					lines = structured("LYL", section)
				default:
					lines = structured("SPL", section)
				}
			default:
				roman := strings.EqualFold(text[m[2]:m[3]], "pronunciation")
				indexed := make(map[int64]int, len(lines))
				for j, l := range lines {
					indexed[l.at()] = j
				}
				for _, v := range structured("SPL", section) {
					if j, ok := indexed[v.at()]; ok {
						if roman {
							lines[j].Roman = v.Text
						} else {
							lines[j].Translation = v.Text
						}
					}
				}
			}
		}
	case "LYS", "LYL", "MPL2", "SPL", "TRC":
		var offset int64
		if m := lineOffset.FindStringSubmatch(text); m != nil {
			offset = number(m[1])
		}
		for _, row := range strings.Split(text, "\n") {
			row = strings.TrimSpace(row)
			if len(row) == 0 || len(row) > 65536 || row[0] != '[' {
				continue
			}
			var l echoLyric
			switch kind {
			case "LYS":
				prop := role.FindStringSubmatch(row)
				if prop == nil {
					continue
				}
				code := number(prop[1])
				pos := len(prop[0])
				for _, m := range word.FindAllStringSubmatchIndex(row, -1) {
					start := number(row[m[2]:m[3]])
					end := start + number(row[m[4]:m[5]])
					if l.Time == nil {
						l.Time = &start
					}
					l.End = &end
					l.syllable(start, end, row[pos:m[0]])
					pos = m[1]
				}
				if l.Time == nil || pos != len(row) {
					continue
				}
				if code%3 != 0 {
					l.Agent = fmt.Sprintf("v%d", code%3)
				}
				if code >= 6 && len(lines) > 0 {
					owner := &lines[len(lines)-1]
					owner.Background = append(owner.Background, l)
					continue
				}
			case "LYL", "MPL2":
				pat, scale := wordHead, int64(1)
				if kind == "MPL2" {
					pat, scale = shortPair, 100
				}
				m := pat.FindStringSubmatch(row)
				if m == nil || !strings.HasPrefix(row, m[0]) {
					continue
				}
				l = timed(number(m[1])*scale, number(m[2])*scale, strings.ReplaceAll(row[len(m[0]):], "|", "\n"))
			case "SPL", "TRC":
				m := LRCStamp.FindStringSubmatch(row)
				if m == nil || !strings.HasPrefix(row, m[0]) {
					continue
				}
				start := max(0, stamp(m)-offset)
				l = timed(start, 0, "")
				if kind == "TRC" {
					data := row[len(m[0]):]
					idx := durationTag.FindAllStringSubmatchIndex(data, -1)
					for i, k := range idx {
						to := len(data)
						if i+1 < len(idx) {
							to = idx[i+1][0]
						}
						end := start + number(data[k[2]:k[3]])
						l.syllable(start, end, data[k[1]:to])
						start = end
						l.End = &end
					}
					if len(idx) == 0 {
						l.Text = data
					}
				} else {
					l.Words = wordsFromLRC(row, offset)
					l.Text = LRCStamp.ReplaceAllString(row, "")
					if len(l.Words) > 0 {
						l.End = l.Words[len(l.Words)-1].End
						if last := strings.LastIndexByte(row, '['); last > 0 {
							if t := LRCStamp.FindStringSubmatch(row[last:]); t != nil && len(t[0]) == len(row)-last {
								if end := stamp(t) - offset; end > start && (l.End == nil || end > *l.End) {
									l.End = &end
								}
							}
						}
					}
				}
			}
			if l.Text != "" {
				lines = append(lines, l)
			}
		}
	case "SBV", "SUB", "SAMI":
		pat := sbvRow
		if kind == "SAMI" {
			pat = syncTag
		}
		idx := pat.FindAllStringSubmatchIndex(text, -1)
		for i, m := range idx {
			to := len(text)
			if i+1 < len(idx) {
				to = idx[i+1][0]
			}
			body := cleanXML(text[m[1]:to])
			if body == "" {
				continue
			}
			start := number(text[m[2]:m[3]])
			end := int64(0)
			if kind == "SBV" || kind == "SUB" {
				start = parseClock(text[m[2]:m[3]])
				end = parseClock(text[m[4]:m[5]])
				if kind == "SUB" {
					body = subBreak.ReplaceAllString(body, "\n")
				}
			} else if i+1 < len(idx) {
				end = number(text[idx[i+1][2]:idx[i+1][3]])
			}
			lines = append(lines, timed(start, end, body))
		}
	case "YTT":
		for _, m := range subText.FindAllStringSubmatch(text, -1) {
			start, dur := subTimes(m[2])
			if start < 0 {
				continue
			}
			l := timed(start, start+dur, "")
			words := subWord.FindAllStringSubmatch(m[3], -1)
			for _, w := range words {
				offset, _ := subTimes(w[1])
				l.syllable(start+max(0, offset), 0, html.UnescapeString(xmlTag.ReplaceAllString(w[2], "")))
			}
			if len(l.Words) == 0 {
				l.Text = cleanXML(m[3])
			}
			if l.Text != "" {
				lines = append(lines, l)
			}
		}
	case "BCC", "JSON3", "Lyrics JSON":
		return jsonLines(kind, text)
	case "Lyrics YAML":
		return yamlLines(text)
	}
	return lines
}

func cleanXML(s string) string {
	return strings.TrimSpace(html.UnescapeString(xmlTag.ReplaceAllString(rawBreak.ReplaceAllString(s, "\n"), "")))
}
func subTimes(attrs string) (int64, int64) {
	start, duration := int64(-1), int64(0)
	for _, m := range subAttr.FindAllStringSubmatch(attrs, -1) {
		switch m[1] {
		case "t":
			start = number(m[2])
		case "d":
			duration = number(m[2])
		case "start":
			start = parseClock(m[2])
		case "dur":
			duration = parseClock(m[2])
		}
	}
	return start, duration
}

func shiftStructured(kind, text string, delta int64) (string, error) {
	shift := func(ms int64) int64 { return max(0, ms+delta) }
	ms := func(s string) string { return strconv.FormatInt(shift(number(s)), 10) }
	secs := func(s string) string { return strconv.FormatFloat(float64(shift(parseClock(s)))/1000, 'f', -1, 64) }
	pair := func(re *regexp.Regexp, raw string) string {
		return re.ReplaceAllStringFunc(raw, func(s string) string {
			m := re.FindStringSubmatchIndex(s)
			edit := ms
			if kind == "LAB" {
				edit = func(v string) string {
					return strconv.FormatFloat(float64(shift(parseClock(v)))/1000, 'f', 6, 64)
				}
			}
			if kind == "MPL2" {
				edit = func(s string) string { return strconv.FormatInt(shift(number(s)*100)/100, 10) }
			}
			if kind == "SBV" || kind == "SUB" || kind == "KSC" {
				edit = func(s string) string {
					v := shift(parseClock(s))
					if kind == "SUB" {
						return centisecondTime(v)
					}
					if kind == "SBV" {
						return SubtitleTime(v, true)
					}
					return Time(v)
				}
			}
			return s[:m[2]] + edit(s[m[2]:m[3]]) + s[m[3]:m[4]] + edit(s[m[4]:m[5]]) + s[m[5]:]
		})
	}
	switch kind {
	case "MicroDVD":
		return shiftFrames(text, delta)
	case "KSC":
		return pair(kscRow, text), nil
	case "LAB":
		return pair(labRow, text), nil
	case "SBV", "SUB":
		return pair(sbvRow, text), nil
	case "MPL2":
		return pair(shortPair, text), nil
	case "LYL":
		return pair(wordHead, text), nil
	case "LYS", "LQE":
		v := word.ReplaceAllStringFunc(text, func(s string) string { m := word.FindStringSubmatch(s); return "(" + ms(m[1]) + s[1+len(m[1]):] })
		if kind == "LQE" {
			v = pair(wordHead, v)
			v = LRCStamp.ReplaceAllStringFunc(v, func(s string) string {
				return s[:1] + Time(shift(stamp(LRCStamp.FindStringSubmatch(s)))) + s[len(s)-1:]
			})
		}
		return v, nil
	case "SAMI", "Lyrics YAML":
		pat := syncTag
		if kind == "Lyrics YAML" {
			pat = yamlNumber
		}
		return pat.ReplaceAllStringFunc(text, func(s string) string {
			m := pat.FindStringSubmatchIndex(s)
			return s[:m[2]] + ms(s[m[2]:m[3]]) + s[m[3]:]
		}), nil
	case "YTT":
		return subHead.ReplaceAllStringFunc(text, func(head string) string {
			return subAttr.ReplaceAllStringFunc(head, func(s string) string {
				m := subAttr.FindStringSubmatch(s)
				switch m[1] {
				case "t":
					return strings.Replace(s, m[2], ms(m[2]), 1)
				case "start":
					return strings.Replace(s, m[2], secs(m[2]), 1)
				}
				return s
			})
		}), nil
	case "BCC", "JSON3", "Lyrics JSON":
		if !json.Valid([]byte(text)) {
			return text, errors.New("请先修复 JSON 格式")
		}
		return jsonNumber.ReplaceAllStringFunc(text, func(s string) string {
			m := jsonNumber.FindStringSubmatch(s)
			key, v := m[1], m[2]
			isSeconds := key == "from" || key == "to"
			if kind == "BCC" && isSeconds {
				return strings.TrimSuffix(s, v) + secs(v)
			}
			if (kind == "JSON3" && key == "tStartMs") || (kind == "Lyrics JSON" && !isSeconds && key != "tStartMs") {
				n, e := strconv.ParseFloat(v, 64)
				if e == nil {
					return strings.TrimSuffix(s, v) + strconv.FormatInt(shift(int64(n+.5)), 10)
				}
			}
			return s
		}), nil
	}
	return text, errors.New("未检测到可调整的时间戳")
}
