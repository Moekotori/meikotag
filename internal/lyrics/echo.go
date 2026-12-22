package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ECHO's portable JSON stores absolute millisecond timing. Use the document
// offset for whole-song shifts so word boundaries, harmonies, agent IDs and
// future metadata do not have to be rebuilt or discarded.
const EchoJSON = "ECHO JSON"

type echoSong struct {
	Schema   string      `json:"schema"`
	Version  int         `json:"version"`
	Offset   int64       `json:"offsetMs"`
	Kind     string      `json:"kind,omitempty"`
	Title    string      `json:"title,omitempty"`
	Artist   string      `json:"artist,omitempty"`
	Album    string      `json:"album,omitempty"`
	Duration float64     `json:"durationSeconds,omitempty"`
	Lines    []echoLyric `json:"lines"`
}
type echoLyric struct {
	Time        *int64      `json:"timeMs"`
	Legacy      *int64      `json:"time_ms,omitempty"`
	End         *int64      `json:"endMs,omitempty"`
	Text        string      `json:"text"`
	Translation string      `json:"translation,omitempty"`
	Roman       string      `json:"romanization,omitempty"`
	Kana        string      `json:"kana,omitempty"`
	Words       []echoWord  `json:"words,omitempty"`
	Agent       string      `json:"agentId,omitempty"`
	Background  []echoLyric `json:"backgroundVocals,omitempty"`
}
type echoWord struct {
	Time   *int64 `json:"startMs"`
	Legacy *int64 `json:"start_ms,omitempty"`
	Start  *int64 `json:"time_ms,omitempty"`
	End    *int64 `json:"endMs,omitempty"`
	Text   string `json:"text"`
}

func (l echoLyric) at() int64 {
	if l.Time != nil {
		return *l.Time
	}
	if l.Legacy != nil {
		return *l.Legacy
	}
	return -1
}
func readEcho(text string) (echoSong, error) {
	var doc echoSong
	if len(text) > MaxBytes || json.Unmarshal([]byte(text), &doc) != nil || doc.Schema != "echo.lyrics" || doc.Version != 1 || doc.Lines == nil {
		return doc, errors.New("无法解析 ECHO 歌词文档，请检查 schema、version 和 lines")
	}
	return doc, nil
}
func echoPreview(text string) []Line {
	d, e := readEcho(text)
	if e != nil {
		return nil
	}
	var lines []Line
	for _, l := range d.Lines {
		at := l.at()
		if at >= 0 {
			at = max(0, at-d.Offset)
		}
		line := Line{Start: at, Text: l.Text}
		if l.End != nil {
			line.End = max(0, *l.End-d.Offset)
		}
		if l.Translation != "" {
			line.Text += "\n" + l.Translation
		}
		if l.Roman != "" {
			line.Text += "\n" + l.Roman
		}
		lines = append(lines, line)
	}
	return lines
}
func shiftEcho(text string, delta int64) (string, error) {
	d, e := readEcho(text)
	if e != nil {
		return text, e
	}
	if d.Offset-delta < -2147483648 || d.Offset-delta > 2147483647 {
		return text, errors.New("偏移量超出 ECHO 的范围")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return text, err
	}
	raw["offsetMs"] = json.RawMessage(strconv.FormatInt(d.Offset-delta, 10))
	b, err := json.MarshalIndent(raw, "", "  ")
	return string(b), err
}
func CacheDocument(b []byte, offset int64) string {
	if len(b) == 0 || len(b) > MaxBytes || !json.Valid(b) || !strings.HasPrefix(strings.TrimSpace(string(b)), "[") {
		return ""
	}
	return fmt.Sprintf(`{"schema":"echo.lyrics","version":1,"offsetMs":%d,"lines":%s}`, offset, b)
}
func EchoTracks(text string) (map[string][]string, error) {
	d, e := readEcho(text)
	if e != nil {
		return nil, e
	}
	m := map[string][]string{}
	add := func(k, pre, v string) {
		if v != "" {
			m[k] = append(m[k], pre+v)
		}
	}
	for _, l := range d.Lines {
		pre := ""
		if t := l.at(); t >= 0 {
			pre = "[" + Time(max(0, t-d.Offset)) + "]"
		}
		add("LYRICS", pre, l.Text)
		add("LYRICS:TRANSLATION", pre, l.Translation)
		add("LYRICS:ROMANIZATION", pre, l.Roman)
		add("LYRICS:KANA", pre, l.Kana)
		if len(l.Words) > 0 {
			var b strings.Builder
			for _, w := range l.Words {
				t := w.Time
				if t == nil {
					t = w.Legacy
				}
				if t == nil {
					t = w.Start
				}
				if t != nil && *t >= 0 {
					b.WriteString("<" + Time(max(0, *t-d.Offset)) + ">")
				}
				b.WriteString(w.Text)
				if w.End != nil {
					b.WriteString("<" + Time(max(0, *w.End-d.Offset)) + ">")
				}
			}
			add("LYRICS:WORD", pre, b.String())
		}
	}
	for k, lines := range m {
		m[k] = []string{strings.Join(lines, "\n")}
	}
	if len(m) == 0 {
		return m, errors.New("ECHO 文档中没有可拆分的歌词")
	}
	return m, nil
}

func wordsFromLRC(line string, offset int64) []echoWord {
	stamps := LRCStamp.FindAllStringSubmatchIndex(line, -1)
	var result []echoWord
	for i, m := range stamps {
		end := len(line)
		if i+1 < len(stamps) {
			end = stamps[i+1][0]
		}
		text := line[m[1]:end]
		if text == "" {
			continue
		}
		t := max(0, stamp(LRCStamp.FindStringSubmatch(line[m[0]:m[1]]))-offset)
		w := echoWord{Time: &t, Text: text}
		if end < len(line) {
			t2 := stamp(LRCStamp.FindStringSubmatch(line[end:])) - offset
			if t2 >= t {
				w.End = &t2
			}
		}
		result = append(result, w)
	}
	return result
}
func buildEcho(tags map[string][]string, duration int64) (string, error) {
	get := func(k string) string {
		if len(tags[k]) > 0 {
			return tags[k][0]
		}
		return ""
	}
	raw := get("LYRICS")
	if Detect(raw) == bundleJSON {
		book, err := OpenSheet(tags, duration, Main)
		if err != nil {
			return "", err
		}
		if len(book.Notes) > 0 {
			return "", errors.New(strings.Join(book.Notes, "，"))
		}
		return book.Echo()
	}
	if Detect(raw) == EchoJSON {
		return mergeCompanionText(raw, tags, false)
	}
	if original := get("LYRICS:ECHO"); original != "" {
		if originalTracks, err := EchoTracks(original); err == nil && slices.Equal(originalTracks["LYRICS"], tags["LYRICS"]) && slices.Equal(originalTracks["LYRICS:WORD"], tags["LYRICS:WORD"]) {
			return mergeCompanionText(original, tags, true)
		}
	}
	if get("LYRICS:ECHO") != "" || Detect(raw) == "TTML" {
		// Equivalent enhanced LRC can spell a shared boundary once or twice.
		// Reattach aligned rich rows before falling back to the plain exporter.
		if book, err := OpenSheet(tags, duration, Main); err == nil && (book.root != nil || book.Source == "TTML") && len(book.Notes) == 0 {
			return book.Echo()
		}
	}
	if raw == "" {
		raw = get("LYRICS:WORD")
	}
	d := echoSong{Schema: "echo.lyrics", Version: 1, Title: get("TITLE"), Artist: strings.Join(tags["ARTIST"], " / "), Album: get("ALBUM"), Duration: float64(duration) / 1000, Kind: "plain"}
	index := map[int64]int{}
	d.Lines = structured(Detect(raw), raw)
	if len(d.Lines) > 0 {
		d.Kind = "synced"
		for i, l := range d.Lines {
			index[l.at()] = i
		}
	} else {
		for i, l := range Parse(raw) {
			line := echoLyric{Time: &l.Start, Text: l.Text}
			if l.Start >= 0 {
				d.Kind = "synced"
				index[l.Start] = i
			}
			if l.End > l.Start && l.End > 0 {
				line.End = &l.End
			}
			d.Lines = append(d.Lines, line)
		}
	}
	if len(d.Lines) == 0 {
		return "", errors.New("没有可导出的原文歌词")
	}
	for _, key := range []string{"LYRICS:TRANSLATION", "LYRICS:ROMANIZATION", "LYRICS:KANA"} {
		used := make(map[int]bool)
		for i, l := range Parse(get(key)) {
			if strings.TrimSpace(l.Text) == "" {
				continue
			}
			if l.Start >= 0 {
				n, ok := index[l.Start]
				if !ok {
					return "", fmt.Errorf("%s 的 %s 与原文不匹配，请先校准时间", key, Time(l.Start))
				}
				i = n
			}
			if i >= len(d.Lines) || used[i] {
				return "", fmt.Errorf("%s 行数或时间戳与原文不匹配", key)
			}
			used[i] = true
			line := &d.Lines[i]
			switch key {
			case "LYRICS:TRANSLATION":
				line.Translation = l.Text
			case "LYRICS:ROMANIZATION":
				line.Roman = l.Text
			case "LYRICS:KANA":
				line.Kana = l.Text
			}
		}
	}
	wordText := get("LYRICS:WORD")
	if wordText == "" && len(d.Lines) > 0 && len(d.Lines[0].Words) > 0 {
		b, e := json.MarshalIndent(d, "", "  ")
		return string(b), e
	}
	if wordText == "" {
		wordText = raw
	}
	var offset int64
	if m := lineOffset.FindStringSubmatch(wordText); m != nil {
		offset = number(m[1])
	}
	for _, line := range strings.Split(wordText, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if m := LRCStamp.FindStringSubmatch(line); m != nil && strings.Contains(line, "<") {
			if i, ok := index[max(0, stamp(m)-offset)]; ok {
				d.Lines[i].Words = wordsFromLRC(line, offset)
			}
		} else if m := wordHead.FindStringSubmatch(line); m != nil && (word.MatchString(line) || kTag.MatchString(line)) {
			if i, ok := index[number(m[1])]; ok {
				d.Lines[i].Words = parseWordTiming(line)
				end := number(m[1]) + number(m[2])
				d.Lines[i].End = &end
			}
		}
	}
	b, e := json.MarshalIndent(d, "", "  ")
	return string(b), e
}
func parseWordTiming(line string) []echoWord {
	h := wordHead.FindStringSubmatch(line)
	if h == nil {
		return nil
	}
	start := number(h[1])
	v := wordHead.ReplaceAllString(line, "")
	times := word.FindAllStringSubmatchIndex(v, -1)
	krc := kTag.MatchString(v)
	if krc {
		times = kTag.FindAllStringSubmatchIndex(v, -1)
	}
	var out []echoWord
	for n, m := range times {
		timing := strings.Split(v[m[0]+1:m[1]-1], ",")
		if len(timing) < 2 {
			continue
		}
		from := number(timing[0])
		if krc {
			from += start
		}
		to := from + number(timing[1])
		next := len(v)
		if n+1 < len(times) {
			next = times[n+1][0]
		}
		text := v[m[1]:next]
		if !krc && len(timing) == 2 {
			prev := 0
			if n != 0 {
				prev = times[n-1][1]
			}
			text = v[prev:m[0]]
		}
		if text != "" {
			out = append(out, echoWord{Time: &from, End: &to, Text: text})
		}
	}
	return slices.Clip(out)
}
