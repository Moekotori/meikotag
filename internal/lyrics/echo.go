package lyrics

import (
	"cmp"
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

func indexEchoLines(lines []echoLyric) cuePositions {
	at := make(cuePositions, len(lines))
	for i, l := range lines {
		if t := l.at(); t >= 0 {
			at[t] = append(at[t], i)
		}
	}
	return at
}

func buildEcho(tags map[string][]string, duration int64) (string, error) {
	raw := tagValue(tags, Main)
	kind := Detect(raw)
	if kind == EchoJSON {
		return mergeCompanionText(raw, tags, false)
	}
	original := tagValue(tags, "LYRICS:ECHO")
	if original != "" && kind != bundleJSON {
		if old, err := EchoTracks(original); err == nil && slices.Equal(old[Main], tags[Main]) && slices.Equal(old[Word], tags[Word]) {
			return mergeCompanionText(original, tags, true)
		}
	}
	if kind == bundleJSON || kind == "TTML" || original != "" {
		// Equivalent enhanced LRC can spell a shared boundary once or twice.
		// Reattach aligned rich rows before falling back to the plain exporter.
		book, err := OpenSheet(tags, duration, Main)
		if err != nil {
			return "", err
		}
		if book.root != nil || kind == bundleJSON || kind == "TTML" {
			if len(book.Notes) > 0 {
				return "", errors.New(strings.Join(book.Notes, "，"))
			}
			return book.Echo()
		}
	}

	if raw == "" {
		raw = tagValue(tags, Word)
		kind = Detect(raw)
	}
	lines, err := exportEchoLines(tags, kind, raw)
	if err != nil {
		return "", err
	}
	d := echoSong{
		Schema: "echo.lyrics", Version: 1, Kind: "plain", Lines: lines,
		Title: tagValue(tags, "TITLE"), Artist: strings.Join(tags["ARTIST"], " / "),
		Album: tagValue(tags, "ALBUM"), Duration: float64(duration) / 1000,
	}
	for _, line := range lines {
		if line.at() >= 0 {
			d.Kind = "synced"
			break
		}
	}
	b, err := json.MarshalIndent(d, "", "  ")
	return string(b), err
}

// Keep the source rows for structured formats: the editor exposes only the
// first backing vocal. Use the editor's alignment checks for separate tracks.
func exportEchoLines(tags map[string][]string, kind, raw string) ([]echoLyric, error) {
	lines := structured(kind, raw)
	var sheet Sheet
	if len(lines) == 0 {
		rows, _, err := readRows(raw)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, errors.New("没有可导出的原文歌词")
		}
		sheet.Cues = rows
	}

	writeTiming := len(lines) == 0
	for _, key := range lanes[1:] {
		text := tagValue(tags, key)
		if text == "" || key == Word && text == raw {
			continue
		}
		if sheet.Cues == nil {
			sheet.Cues = make([]Cue, len(lines))
			for i, l := range lines {
				sheet.Cues[i] = fromEcho(l, 0)
			}
		}
		if err := sheet.Attach(key, text, false); err != nil {
			return nil, fmt.Errorf("%s · %w", key, err)
		}
		if key == Word {
			writeTiming = true
		}
	}

	if len(lines) == 0 {
		sheet.Cues = slices.DeleteFunc(sheet.Cues, func(c Cue) bool {
			return c.Start < 0 && strings.TrimSpace(c.Text) == "" && c.Translation == "" && c.Roman == "" && c.Kana == ""
		})
		slices.SortStableFunc(sheet.Cues, func(a, b Cue) int { return cmp.Compare(a.Start, b.Start) })
		lines = make([]echoLyric, len(sheet.Cues))
	}
	for i, c := range sheet.Cues {
		line := &lines[i]
		line.Translation, line.Roman, line.Kana = c.Translation, c.Roman, c.Kana
		if !writeTiming {
			continue
		}
		line.Time, line.Text = new(c.Start), c.Text
		if c.End > 0 {
			line.End = new(c.End)
		}
		line.Words = line.Words[:0]
		for _, w := range c.Words {
			line.addWord(w.Start, w.End, w.Text)
		}
	}
	return lines, nil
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
