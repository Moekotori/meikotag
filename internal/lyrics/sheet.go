package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
)

// Sheet is independent of the audio container and of the UI. All times are
// audible positions in milliseconds. -1 means untimed, end 0 means automatic.
type Beat struct {
	Text       string
	Start, End int64
	source     *wordSource
}
type Cue struct {
	Start, End                                                      int64
	Text, Translation, Roman, Kana, Agent, AgentName, Part, Backing string
	Words                                                           []Beat
	source                                                          *cueSource
}
type cueSource struct {
	fields   map[string]json.RawMessage
	original Cue
}
type wordSource struct{ fields map[string]json.RawMessage }
type Sheet struct {
	Cues              []Cue
	Duration          int64
	Source, Key, Mode string
	Notes             []string
	tags              map[string][]string
	base              []Cue
	blocked           map[string]bool
	headers           map[string][]string
	root              map[string]json.RawMessage
	offset            int64
	initialMode       string
	imported          bool
	originalTTML      string
}

const (
	MaxLines  = 100_000
	Separated = "LRC 分轨"
	Main      = "LYRICS"
	Trans     = "LYRICS:TRANSLATION"
	Roman     = "LYRICS:ROMANIZATION"
	Kana      = "LYRICS:KANA"
	Word      = "LYRICS:WORD"
)

var lanes = []string{Main, Trans, Roman, Kana, Word}

func tagValue(tags map[string][]string, k string) string {
	if v := tags[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}
func (c Cue) Value(key string) string {
	switch key {
	case Main:
		return c.Text
	case Trans:
		return c.Translation
	case Roman:
		return c.Roman
	case Kana:
		return c.Kana
	case "agent":
		return c.Agent
	case "singer":
		return c.AgentName
	case "part":
		return c.Part
	case "backing":
		return c.Backing
	}
	return ""
}
func (c *Cue) Set(key, value string) {
	switch key {
	case Main:
		if c.Text != value && len(c.Words) > 0 {
			c.Words = retouch(c.Words, value)
		}
		c.Text = value
	case Trans:
		c.Translation = value
	case Roman:
		c.Roman = value
	case Kana:
		c.Kana = value
	case "agent":
		c.Agent = value
	case "singer":
		c.AgentName = value
	case "part":
		c.Part = value
	case "backing":
		c.Backing = value
	}
}
func (s *Sheet) EndAt(i int) int64 {
	if i < 0 || i >= len(s.Cues) {
		return 0
	}
	c := s.Cues[i]
	if c.End > c.Start && c.End > 0 {
		return c.End
	}
	if c.Start < 0 {
		return 0
	}
	if len(c.Words) > 0 && c.Words[len(c.Words)-1].End > c.Start {
		return c.Words[len(c.Words)-1].End
	}
	for _, v := range s.Cues[i+1:] {
		if v.Start > c.Start {
			return v.Start
		}
	}
	if s.Duration > c.Start {
		return min(c.Start+5000, s.Duration)
	}
	return c.Start + 4000
}
func clockOf(p *int64, offset int64) int64 {
	if p == nil || *p < 0 {
		return -1
	}
	return max(0, *p-offset)
}
func fromEcho(l echoLyric, offset int64) Cue {
	c := Cue{Start: -1, Text: l.Text, Translation: l.Translation, Roman: l.Roman, Kana: l.Kana, Agent: l.Agent}
	if len(l.Background) > 0 {
		c.Backing = l.Background[0].Text
	}
	if l.at() >= 0 {
		c.Start = max(0, l.at()-offset)
	}
	if l.End != nil {
		c.End = max(0, *l.End-offset)
	}
	for _, w := range l.Words {
		at := w.Time
		if at == nil {
			at = w.Legacy
		}
		if at == nil {
			at = w.Start
		}
		c.Words = append(c.Words, Beat{Text: w.Text, Start: clockOf(at, offset), End: max(0, clockOf(w.End, offset))})
	}
	return c
}
func readRows(raw string) ([]Cue, []string, error) {
	if len(raw) > MaxBytes {
		return nil, nil, errors.New("歌词超过 4 MiB")
	}
	kind := Detect(raw)
	var cues []Cue
	var header []string
	switch kind {
	case "空白":
		return nil, nil, nil
	case EchoJSON:
		d, err := readEcho(raw)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range d.Lines {
			cues = append(cues, fromEcho(l, d.Offset))
		}
	case "TTML":
		var e error
		cues, e = ttmlCues(raw)
		if e != nil {
			return nil, nil, e
		}
	case bundleJSON:
		var e error
		cues, e = bundleRows(raw)
		if e != nil {
			return nil, nil, e
		}
	case "纯文本", "LRC", "增强 LRC":
		if strings.Count(raw, "\n") > MaxLines {
			return nil, nil, errors.New("逐行编辑最多支持 100,000 行，可继续编辑源文")
		}
		expanded := 0
		offset := int64(0)
		if m := lineOffset.FindStringSubmatch(raw); m != nil {
			offset = number(m[1])
		}
		for _, v := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
			// A space after a timed word is significant for SYLT and LRC.
			line := strings.TrimLeft(v, " \t")
			if lrcMeta.MatchString(line) {
				if !lineOffset.MatchString(line) {
					header = append(header, v)
				}
				continue
			}
			locs := LRCStamp.FindAllStringSubmatch(line, 4097)
			if len(locs) > 4096 {
				return nil, nil, errors.New("单行的时间戳过多，请先拆分原稿")
			}
			if len(locs) == 0 {
				if line != "" || kind == "纯文本" {
					cues = append(cues, Cue{Start: -1, Text: v})
				}
				continue
			}
			value := LRCStamp.ReplaceAllString(line, "")
			var beats []Beat
			if strings.Contains(line, "<") {
				for _, w := range wordsFromLRC(line, offset) {
					beats = append(beats, Beat{Text: w.Text, Start: clockOf(w.Time, 0), End: max(0, clockOf(w.End, 0))})
				}
			}
			for j, m := range locs {
				if m[0][0] == '<' && j > 0 {
					continue
				}
				expanded += len(value) + len(beats)*16
				if expanded > MaxBytes*2 || len(cues) >= MaxLines {
					return nil, nil, errors.New("重复时间戳展开后歌词过长，请在源文里编辑")
				}
				c := Cue{Text: value, Start: max(0, stamp(m)-offset), Words: beats}
				cues = append(cues, c)
			}
		}
	case "YRC", "QRC", "KRC":
		if m := qrcXML.FindStringSubmatch(raw); m != nil {
			raw = html.UnescapeString(m[1])
		}
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if m := wordHead.FindStringSubmatch(line); m != nil {
				start := number(m[1])
				l := timed(start, start+number(m[2]), kTag.ReplaceAllString(word.ReplaceAllString(wordHead.ReplaceAllString(line, ""), ""), ""))
				l.Words = parseWordTiming(line)
				cues = append(cues, fromEcho(l, 0))
			}
		}
	default:
		if rich := structured(kind, raw); len(rich) > 0 {
			for _, l := range rich {
				cues = append(cues, fromEcho(l, 0))
			}
		} else {
			for _, l := range Parse(raw) {
				cues = append(cues, Cue{Text: l.Text, Start: l.Start, End: l.End})
			}
		}
	}
	if len(cues) == 0 && strings.TrimSpace(raw) != "" && len(header) == 0 {
		return nil, nil, errors.New("未识别出歌词行，可继续编辑源文")
	}
	if len(cues) > MaxLines {
		return nil, nil, errors.New("逐行编辑最多支持 100,000 行，可继续编辑源文")
	}
	for i, c := range cues {
		if c.Start < -1 || c.End < -1 || c.Start >= 6_000_000_000 || c.End >= 6_000_000_000 {
			return nil, nil, fmt.Errorf("第 %d 行的时间超出范围，请先检查源文", i+1)
		}
		for _, w := range c.Words {
			if w.Start < -1 || w.End < -1 || w.Start >= 6_000_000_000 || w.End >= 6_000_000_000 {
				return nil, nil, fmt.Errorf("第 %d 行的逐字时间超出范围，请先检查源文", i+1)
			}
		}
	}
	return cues, header, nil
}

func OpenSheet(tags map[string][]string, duration int64, key string) (*Sheet, error) {
	if key == "" || slices.Contains(lanes, key) && (tagValue(tags, Main) != "" || tagValue(tags, Word) != "" || tagValue(tags, "LYRICS:ECHO") != "" || tagValue(tags, key) == "") {
		key = Main
	}
	if key == Main && tagValue(tags, Main) == "" {
		if tagValue(tags, Word) != "" {
			key = Word
		} else if tagValue(tags, "LYRICS:ECHO") != "" {
			key = "LYRICS:ECHO"
		}
	}
	raw := tagValue(tags, key)
	s := &Sheet{Duration: duration, Source: Detect(raw), Key: key, tags: tags, Mode: Separated, blocked: map[string]bool{}, headers: map[string][]string{}}
	rows, headers, e := readRows(raw)
	if e != nil {
		return nil, e
	}
	s.Cues = rows
	if s.Source == "TTML" {
		s.originalTTML = raw
	}
	s.headers[Main] = headers
	switch s.Source {
	case EchoJSON:
		s.Mode = EchoJSON
	case "TTML", "SRT", "VTT", "YRC", "KRC", "QRC":
		s.Mode = s.Source
	case "增强 LRC":
		s.Mode = s.Source
	}
	if strings.HasPrefix(key, "SYLT:") {
		s.Mode = Separated
	}
	// ECHO documents are kept verbatim beside split tracks. When the main
	// text still matches, also recover end points, vocal roles and harmonies.
	doc := raw
	if s.Source != EchoJSON {
		doc = ""
		if rich := tagValue(tags, "LYRICS:ECHO"); rich != "" && key == Main {
			if Detect(rich) == EchoJSON {
				if richRows, _, err := readRows(rich); err == nil && slices.EqualFunc(rows, richRows, func(a, b Cue) bool {
					return a.Start == b.Start && a.Text == strings.ReplaceAll(b.Text, "\n", " / ") || a.Start == b.Start && a.Text == b.Text
				}) {
					doc = rich
					for i, c := range rows {
						if c.End > 0 {
							richRows[i].End = c.End
						}
						if len(c.Words) > 0 {
							richRows[i].Words = c.Words
						}
					}
					s.Cues = richRows
				}
			}
		}
	}
	if doc != "" {
		if err := s.bindEcho(doc); err != nil {
			return nil, err
		}
	}
	if key == Main || key == Word || key == "LYRICS:ECHO" {
		for _, lane := range lanes[1:] {
			text := tagValue(tags, lane)
			if text == "" || lane == key {
				continue
			}
			if err := s.Attach(lane, text, false); err != nil {
				s.blocked[lane] = true
			}
		}
	}
	if len(s.Cues) == 0 {
		s.Cues = []Cue{{Start: -1}}
	}
	s.base = slices.Clone(s.Cues)
	s.initialMode = s.Mode
	s.updateNotes()
	return s, nil
}

// Several singers may enter at the same instant. Each companion track
// consumes matching rows in source order, independently of the other tracks.
type cuePositions map[int64][]int

func (at cuePositions) take(start int64) (int, bool) {
	rows := at[start]
	if len(rows) == 0 {
		return 0, false
	}
	at[start] = rows[1:]
	return rows[0], true
}

// Attach changes a whole lane only if all of its non-empty rows can be
// mapped without collisions. Never silently discard an unmatched verse.
func (s *Sheet) Attach(key, raw string, byIndex bool) error {
	rows, header, err := readRows(raw)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errors.New("文件没有歌词行")
	}
	if key == Main {
		return errors.New("请用打开歌词替换原文")
	}
	cues := slices.Clone(s.Cues)
	if len(cues) == 0 {
		cues = make([]Cue, len(rows))
		for i, l := range rows {
			cues[i] = Cue{Start: l.Start, End: l.End}
		}
	}
	at := cuePositions{}
	for i, c := range cues {
		if !byIndex && c.Start >= 0 {
			at[c.Start] = append(at[c.Start], i)
		}
		if key == Word {
			cues[i].Words = nil
		} else {
			cues[i].Set(key, "")
		}
	}
	for i, l := range rows {
		if l.Text == "" && len(l.Words) == 0 {
			continue
		}
		idx := i
		if !byIndex && l.Start >= 0 {
			var ok bool
			idx, ok = at.take(l.Start)
			if !ok {
				return fmt.Errorf("第 %d 行的 %s 找不到对应原文", i+1, Time(l.Start))
			}
		}
		if idx >= len(cues) {
			return errors.New("轨道行数超过原文")
		}
		if key == Word {
			if len(l.Words) == 0 || len(cues[idx].Words) > 0 {
				return fmt.Errorf("第 %d 行没有匹配的逐字时间", i+1)
			}
			if cues[idx].Text != "" && strings.TrimSpace(cues[idx].Text) != strings.TrimSpace(l.Text) {
				return fmt.Errorf("逐字内容与第 %d 行原文不同", idx+1)
			}
			if cues[idx].Text == "" {
				cues[idx].Text = l.Text
			}
			if byIndex && l.Start >= 0 && cues[idx].Start >= 0 && l.Start != cues[idx].Start {
				l, err = l.Shift(cues[idx].Start - l.Start)
				if err != nil {
					return err
				}
			}
			if cues[idx].Start < 0 {
				cues[idx].Start = l.Start
			}
			if idx < len(s.Cues) {
				old := s.Cues[idx].Words
				for j := range min(len(l.Words), len(old)) {
					if old[j].Text == l.Words[j].Text {
						l.Words[j].source = old[j].source
					}
				}
			}
			cues[idx].Words = l.Words
			if l.End > 0 {
				cues[idx].End = l.End
			}
		} else {
			if cues[idx].Value(key) != "" {
				return fmt.Errorf("第 %d 行重复", idx+1)
			}
			cues[idx].Set(key, l.Text)
		}
	}
	s.Cues = cues
	if s.headers == nil {
		s.headers = make(map[string][]string)
	}
	s.headers[key] = header
	delete(s.blocked, key)
	s.updateNotes()
	return nil
}
func (s *Sheet) updateNotes() {
	s.Notes = nil
	names := map[string]string{Trans: "翻译", Roman: "罗马音", Kana: "假名", Word: "逐字"}
	for _, k := range lanes[1:] {
		if s.blocked[k] {
			s.Notes = append(s.Notes, names[k]+"未对齐，原轨保留")
		}
	}
}
func (s *Sheet) Blocked(k string) bool { return s.blocked[k] }
func (s *Sheet) Clone() *Sheet {
	n := *s
	n.Cues = slices.Clone(s.Cues)
	n.blocked = make(map[string]bool)
	for k, v := range s.blocked {
		n.blocked[k] = v
	}
	n.headers = make(map[string][]string)
	for k, v := range s.headers {
		n.headers[k] = v
	}
	return &n
}
