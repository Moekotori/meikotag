package lyrics

import (
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"meikotag/internal/lazyregexp"
)

// The text is always the editable source. Parsing builds a temporary timeline
// for preview and ECHO export, without discarding the source's private fields.
var (
	kscRow       = lazyregexp.New(`(?im)^\s*karaoke\.add\(\s*'([\d:.]+)'\s*,\s*'([\d:.]+)'\s*,\s*'((?:''|[^'])*)'\s*,\s*'([\d, ]+)'\s*\)`)
	groupedChar  = lazyregexp.New(`\[[^\[\]]+\]|.`)
	role         = lazyregexp.New(`(?m)^\[([0-8])\]`)
	durationTag  = lazyregexp.New(`<(\d{1,8})>`)
	syllableMark = lazyregexp.New(`\d\][^\r\n\[]+\[\d{1,4}:\d`)
	shortPair    = lazyregexp.New(`(?m)^\[(\d{1,8})\]\[(\d{1,8})\]`)
	syncTag      = lazyregexp.New(`(?i)<sync\b[^>]*\bstart\s*=\s*["']?(\d+)[^>]*>`)
	sbvRow       = lazyregexp.New(`(?m)^(\d{1,3}:\d\d:\d\d\.\d{1,3}),(\d{1,3}:\d\d:\d\d\.\d{1,3})[ \t]*$`)
	subText      = lazyregexp.New(`(?is)<(text|p)\b([^>]*)>(.*?)</(?:text|p)>`)
	subAttr      = lazyregexp.New(`(?:^|\s)([A-Za-z_:][\w:.-]*)\s*=\s*("[^"]*"|'[^']*')`)
	subWord      = lazyregexp.New(`(?is)<s\b([^>]*)>(.*?)</s>`)
	subHead      = lazyregexp.New(`(?is)<(?:text|p)\b[^>]*>`)
	rawBreak     = lazyregexp.New(`(?i)<br\s*/?>`)
	yamlNumber   = lazyregexp.New(`(?m)^[ \t]*(?:-[ \t]+)?(?:start_ms|end_ms):[ \t]*(\d+)`)
	quickSection = lazyregexp.New(`(?im)^\[(lyrics|translation|pronunciation):\s*format@([^\]\n,]+)[^\]\n]*\]`)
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
		if strings.Contains(text, `"syncedLyrics"`) || (strings.Contains(text, `"lrc"`) || strings.Contains(text, `"yrc"`)) && strings.Contains(text, `"lyric"`) {
			return bundleJSON
		}
		if frameRow.MatchString(head) {
			return "MicroDVD"
		}
		if strings.Contains(head, `"events"`) && strings.Contains(text, `"tStartMs"`) {
			return "JSON3"
		}
		if strings.Contains(head, `"body"`) && strings.Contains(text, `"from"`) {
			return "BCC"
		}
		if strings.Contains(head, `"lines"`) && (strings.Contains(text, `"startMs"`) || strings.Contains(text, `"start_ms"`) || strings.Contains(text, `"time_ms"`) || strings.Contains(text, `"timeMs"`) || strings.Contains(text, `"startTimeMs"`)) {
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
func (l *echoLyric) addWord(start, end int64, body string) {
	if body == "" {
		return
	}
	w := echoWord{Time: &start, Text: body}
	if end > start {
		w.End = &end
	}
	l.Words = append(l.Words, w)
}

// Join once per line. Appending to the full line at every timing mark
// recopies all preceding text, especially on long caption events.
func (l *echoLyric) wordText() string {
	if len(l.Words) == 1 {
		return l.Words[0].Text
	}
	size := 0
	for _, w := range l.Words {
		size += len(w.Text)
	}
	var b strings.Builder
	b.Grow(size)
	for _, w := range l.Words {
		b.WriteString(w.Text)
	}
	return b.String()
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
		return kscLines(text)
	case "LQE":
		return quickExportLines(text)
	case "LYS", "LYL", "MPL2", "SPL", "TRC":
		return bracketLines(kind, text)
	case "SBV", "SUB", "SAMI":
		return captionLines(kind, text)
	case "YTT":
		return yttLines(text)
	case "BCC", "JSON3", "Lyrics JSON":
		return jsonLines(kind, text)
	case "Lyrics YAML":
		return yamlLines(text)
	}
	return lines
}

func kscLines(text string) []echoLyric {
	var lines []echoLyric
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
			parts[i] = p
			if len(lengths) != len(parts) {
				continue
			}
			next := min(end, start+number(strings.TrimSpace(lengths[i])))
			l.addWord(start, next, p)
			start = next
		}
		l.Text = strings.Join(parts, "")
		lines = append(lines, l)
	}

	return lines
}

func quickExportLines(text string) []echoLyric {
	var lines, translations, pronunciation []echoLyric
	matches := quickSection.FindAllStringSubmatchIndex(text, -1)
	for i, m := range matches {
		end := len(text)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		section := strings.TrimSpace(text[m[1]:end])
		switch strings.ToLower(text[m[2]:m[3]]) {
		case "lyrics":
			kind := "SPL"
			switch strings.ToLower(strings.TrimSpace(text[m[4]:m[5]])) {
			case "lyricify syllable":
				kind = "LYS"
			case "lyricify lines":
				kind = "LYL"
			}
			lines = bracketLines(kind, section)
		case "translation":
			translations = append(translations, bracketLines("SPL", section)...)
		case "pronunciation":
			pronunciation = append(pronunciation, bracketLines("SPL", section)...)
		}
	}

	// Section order is independent of the order of rows within each track.
	for _, lane := range []struct {
		key  string
		rows []echoLyric
	}{{Trans, translations}, {Roman, pronunciation}} {
		if len(lane.rows) == 0 {
			continue
		}
		at := indexEchoLines(lines)
		for _, l := range lane.rows {
			if i, ok := at.take(l.at()); ok {
				if lane.key == Trans {
					lines[i].Translation = l.Text
				} else {
					lines[i].Roman = l.Text
				}
			}
		}
	}
	return lines
}

func bracketLines(kind, text string) []echoLyric {
	var lines []echoLyric
	var offset int64
	if m := lineOffset.FindStringSubmatch(text); m != nil {
		offset = number(m[1])
	}
	for row := range strings.SplitSeq(text, "\n") {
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
				l.addWord(start, end, row[pos:m[0]])
				pos = m[1]
			}
			if l.Time == nil || pos != len(row) {
				continue
			}
			l.Text = l.wordText()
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
			if kind == "TRC" {
				l = trcLine(start, row[len(m[0]):])
			} else {
				l = timed(start, 0, LRCStamp.ReplaceAllString(row, ""))
				l.Words = wordsFromLRC(row, offset)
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

	return lines
}

// A prefix without a duration belongs to the first visible segment.
// Consecutive empty duration tags remain gaps in the timeline.
func trcLine(start int64, data string) echoLyric {
	l := timed(start, 0, "")
	idx := durationTag.FindAllStringSubmatchIndex(data, -1)
	if len(idx) == 0 {
		l.Text = data
		return l
	}
	prefix := data[:idx[0][0]]
	for i, k := range idx {
		to := len(data)
		if i+1 < len(idx) {
			to = idx[i+1][0]
		}
		end := start + number(data[k[2]:k[3]])
		if body := data[k[1]:to]; body != "" {
			l.addWord(start, end, prefix+body)
			prefix = ""
		}
		start = end
		l.End = &end
	}
	l.Text = prefix + l.wordText()
	return l
}

func captionLines(kind, text string) []echoLyric {
	var lines []echoLyric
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

	return lines
}

func yttLines(text string) []echoLyric {
	var lines []echoLyric
	for _, m := range subText.FindAllStringSubmatch(text, -1) {
		start, dur := subTimes(m[2])
		if start < 0 {
			continue
		}
		l := timed(start, start+dur, "")
		body := strings.TrimSpace(m[3])
		spans := subWord.FindAllStringSubmatchIndex(body, -1)
		// Keep the unwrapped text between spans, including spaces, breaks
		// and punctuation, without introducing additional time marks.
		for i, w := range spans {
			from, to := w[0], len(body)
			if i == 0 {
				from = 0
			}
			if i+1 < len(spans) {
				to = spans[i+1][0]
			}
			offset, _ := subTimes(body[w[2]:w[3]])
			l.addWord(start+max(0, offset), 0, captionText(body[from:to]))
		}
		if len(spans) == 0 {
			l.Text = cleanXML(body)
		} else {
			l.Text = l.wordText()
		}
		if l.Text != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func captionText(s string) string {
	if strings.Contains(s, "<") {
		s = xmlTag.ReplaceAllString(rawBreak.ReplaceAllString(s, "\n"), "")
	}
	return html.UnescapeString(s)
}

func cleanXML(s string) string { return strings.TrimSpace(captionText(s)) }

// Consume whole quoted attributes. In particular neither data-t="..." nor
// timing-like text inside another attribute identifies a caption's clock.
func subTimeValue(m []string) (string, string) {
	key := strings.ToLower(m[1])
	value := m[2][1 : len(m[2])-1]
	switch key {
	case "t", "d":
		if _, err := strconv.ParseUint(value, 10, 63); err == nil {
			return key, value
		}
	case "start", "dur":
		if value != "" && strings.Trim(value, "0123456789.") == "" && strings.Count(value, ".") <= 1 && value != "." {
			return key, value
		}
	}
	return "", ""
}

func subTimes(attrs string) (int64, int64) {
	start, duration := int64(-1), int64(0)
	for _, m := range subAttr.FindAllStringSubmatch(attrs, -1) {
		key, value := subTimeValue(m)
		switch key {
		case "t":
			start = number(value)
		case "d":
			duration = number(value)
		case "start":
			start = parseClock(value)
		case "dur":
			duration = parseClock(value)
		}
	}
	return start, duration
}

func shiftStructured(kind, text string, delta int64) (string, error) {
	shift := func(ms int64) int64 { return max(0, ms+delta) }
	ms := func(s string) string { return strconv.FormatInt(shift(number(s)), 10) }
	secs := func(s string) string { return strconv.FormatFloat(float64(shift(parseClock(s)))/1000, 'f', -1, 64) }
	pair := func(re *lazyregexp.Pattern, raw string) string {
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
				key, value := subTimeValue(subAttr.FindStringSubmatch(s))
				switch key {
				case "t":
					return strings.Replace(s, value, ms(value), 1)
				case "start":
					return strings.Replace(s, value, secs(value), 1)
				}
				return s
			})
		}), nil
	case "BCC", "JSON3", "Lyrics JSON", bundleJSON:
		return shiftJSON(kind, text, delta)
	}
	return text, errors.New("未检测到可调整的时间戳")
}
