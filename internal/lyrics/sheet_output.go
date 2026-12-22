package lyrics

import (
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
)

func (c Cue) WordEnd(i int, last int64) int64 {
	w := c.Words[i]
	if w.End > 0 {
		return w.End
	}
	if i+1 < len(c.Words) {
		return c.Words[i+1].Start
	}
	return last
}
func (s *Sheet) Validate(mode string) (int, error) {
	if len(s.Cues) == 0 {
		return 0, errors.New("请至少保留一行歌词")
	}
	requireTime := extraFormat(mode) || mode == "SRT" || mode == "VTT" || mode == "YRC" || mode == "KRC" || mode == "QRC" || strings.HasPrefix(s.Key, "SYLT:")
	for i, c := range s.Cues {
		fail := func(note string) (int, error) { return i, fmt.Errorf("第 %d 行 · %s", i+1, note) }
		if requireTime && c.Start < 0 {
			return fail("缺少开始时间")
		}
		if c.End > 0 && (c.Start < 0 || c.End <= c.Start) {
			return fail("结束时间需要晚于开始时间")
		}
		if c.Start >= 6_000_000_000 || c.End >= 6_000_000_000 {
			return fail("时间过长")
		}
		if len(c.Words) > 0 && WordText(c.Words) != c.Text && (c.source == nil || c.Text != c.source.original.Text || !slices.Equal(c.source.original.Words, c.Words)) {
			return fail("逐字内容与原文不一致，请重新划分")
		}
		for j, w := range c.Words {
			if w.Start >= 6_000_000_000 || w.End >= 6_000_000_000 {
				return fail(fmt.Sprintf("第 %d 个词的时间超出范围", j+1))
			}
			if w.Text == "" {
				return fail(fmt.Sprintf("第 %d 个词为空", j+1))
			}
			if w.Start < 0 || c.Start < 0 || w.Start < c.Start {
				return fail(fmt.Sprintf("第 %d 个词的时间早于原文", j+1))
			}
			if j > 0 && w.Start < c.Words[j-1].Start {
				return fail(fmt.Sprintf("第 %d 个词时间倒序", j+1))
			}
			if w.End > 0 && w.End < w.Start || c.End > 0 && (w.End > c.End || w.Start > c.End) {
				return fail(fmt.Sprintf("第 %d 个词的结束时间超出范围", j+1))
			}
		}
	}
	return -1, nil
}

func (s *Sheet) lrc(lane string, enhanced bool) string {
	var lines []string
	for _, c := range s.Cues {
		text := c.Value(lane)
		if lane == Word && len(c.Words) == 0 {
			continue
		}
		if lane != Main && lane != Word && text == "" {
			continue
		}
		var b strings.Builder
		if c.Start >= 0 {
			b.WriteString("[" + Time(c.Start) + "]")
		}
		if enhanced && len(c.Words) > 0 {
			for j, w := range c.Words {
				b.WriteString("<" + Time(w.Start) + ">")
				b.WriteString(w.Text)
				if w.End > 0 && (j+1 == len(c.Words) || w.End != c.Words[j+1].Start) {
					b.WriteString("<" + Time(w.End) + ">")
				}
			}
		} else {
			b.WriteString(text)
		}
		lines = append(lines, strings.ReplaceAll(b.String(), "\n", " / "))
	}
	if len(lines) == 0 {
		return ""
	}
	if h := s.headers[lane]; len(h) > 0 {
		lines = append(slices.Clone(h), lines...)
	}
	return strings.Join(lines, "\n")
}

// Lanes exposes the current text for field-by-field lookup, independent
// of the final storage format. Unaligned tags stay on their original values.
func (s *Sheet) Lanes() map[string]string {
	out := make(map[string]string, len(lanes))
	for _, k := range lanes {
		if !s.blocked[k] {
			out[k] = s.lrc(k, k == Word)
		}
	}
	return out
}

func (s *Sheet) Render(mode string) (string, error) {
	if _, e := s.Validate(mode); e != nil {
		return "", e
	}
	if extraFormat(mode) {
		return s.renderExtra(mode)
	}
	if mode == Separated && strings.HasPrefix(s.Key, "SYLT:") {
		// ID3 stores an event for each start. Emit each timed word as an
		// event instead of treating enhanced LRC markup as literal text.
		var events []string
		add := func(ms int64, text string) {
			events = append(events, "["+Time(ms)+"]"+strings.ReplaceAll(text, "\n", " / "))
		}
		for _, c := range s.Cues {
			if len(c.Words) == 0 {
				add(c.Start, c.Text)
			} else {
				for _, w := range c.Words {
					add(w.Start, w.Text)
				}
			}
		}
		return strings.Join(events, "\n"), nil
	}
	switch mode {
	case Separated, "LRC":
		return s.lrc(Main, false), nil
	case "增强 LRC":
		return s.lrc(Main, true), nil
	case EchoJSON:
		return s.Echo()
	case "TTML":
		return s.ttml(), nil
	case "TXT", "SRT", "VTT", "KRC", "YRC", "QRC":
	default:
		return "", errors.New("请选择歌词格式")
	}
	var b strings.Builder
	if mode == "VTT" {
		b.WriteString("WEBVTT\n\n")
	}
	for i, c := range s.Cues {
		end := s.EndAt(i)
		switch mode {
		case "TXT":
			b.WriteString(c.Text + "\n")
		case "SRT", "VTT":
			if mode == "SRT" {
				fmt.Fprintf(&b, "%d\n", i+1)
			}
			payload := html.EscapeString(c.Text)
			if mode == "VTT" && len(c.Words) > 0 {
				var err error
				payload, err = vttWords(c, end)
				if err != nil {
					return "", fmt.Errorf("第 %d 行 · %w", i+1, err)
				}
			}
			fmt.Fprintf(&b, "%s --> %s\n%s\n\n", SubtitleTime(c.Start, mode == "VTT"), SubtitleTime(end, mode == "VTT"), payload)
		default:
			fmt.Fprintf(&b, "[%d,%d]", c.Start, end-c.Start)
			if len(c.Words) == 0 && c.Text != "" {
				c.Words = []Beat{{Start: c.Start, End: end, Text: c.Text}}
			}
			for j, w := range c.Words {
				dur := max(0, c.WordEnd(j, end)-w.Start)
				switch mode {
				case "KRC":
					fmt.Fprintf(&b, "<%d,%d,0>%s", w.Start-c.Start, dur, w.Text)
				case "YRC":
					fmt.Fprintf(&b, "(%d,%d,0)%s", w.Start, dur, w.Text)
				case "QRC":
					fmt.Fprintf(&b, "%s(%d,%d)", w.Text, w.Start, dur)
				}
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

func (s *Sheet) changed(lane string) bool {
	if s.imported && lane == Main {
		return true
	}
	if len(s.Cues) != len(s.base) {
		populated := func(c Cue) bool { return c.Value(lane) != "" || lane == Word && len(c.Words) > 0 }
		return lane == Main || slices.ContainsFunc(s.Cues, populated) || slices.ContainsFunc(s.base, populated)
	}
	for i, c := range s.Cues {
		old := s.base[i]
		if c.Start != old.Start && (lane == Main || lane == Word && len(c.Words) > 0 || c.Value(lane) != "") {
			return true
		}
		if c.Value(lane) != old.Value(lane) {
			return true
		}
		if lane == Word && !slices.Equal(c.Words, old.Words) {
			return true
		}
	}
	return false
}

// Patch returns only the edited tracks. Keep subsequent values under the
// same tag untouched, as well as custom lyric tracks that were not aligned.
func (s *Sheet) Patch() (map[string][]string, error) {
	if loss := s.NamedLoss(); loss != "" {
		return nil, fmt.Errorf("当前轨道无法保存%s，请使用 ECHO JSON 或单独导出", loss)
	}
	text, err := s.Render(s.Mode)
	if err != nil {
		return nil, err
	}
	result := make(map[string][]string)
	put := func(k, v string) {
		if tagValue(s.tags, k) == v {
			return
		}
		var next []string
		if strings.TrimSpace(v) != "" {
			next = []string{v}
		}
		if len(s.tags[k]) > 1 {
			next = append(next, s.tags[k][1:]...)
		}
		result[k] = next
	}
	primary := s.Key
	if primary == Word || primary == "LYRICS:ECHO" {
		primary = Main
	}
	before := tagValue(s.tags, primary)
	wordEdit := s.changed(Word)
	extra := false
	for i, c := range s.Cues {
		if i >= len(s.base) {
			extra = true
			break
		}
		v := s.base[i]
		if c.End != v.End || c.Agent != v.Agent || c.AgentName != v.AgentName || c.Part != v.Part || c.Backing != v.Backing {
			extra = true
			break
		}
	}
	companion := s.changed(Trans) || s.changed(Roman) || s.changed(Kana)
	if s.Mode == s.initialMode && !s.changed(Main) && !wordEdit && !extra && !companion {
		return result, nil
	}
	simple := s.Source == "LRC" || s.Source == "增强 LRC" || s.Source == "纯文本" || s.Source == "空白"
	multilingual := s.Mode == EchoJSON || s.Mode == "TTML"
	syncEvents := strings.HasPrefix(primary, "SYLT:")
	if s.Mode != s.initialMode || s.changed(Main) || syncEvents && wordEdit || s.Mode != Separated && (wordEdit || extra || multilingual && companion) {
		if before != "" && before != text && (!simple || s.Mode != s.initialMode || s.imported) && s.Source != EchoJSON && tagValue(s.tags, "LYRICS:SOURCE") == "" {
			put("LYRICS:SOURCE", before)
		}
		put(primary, text)
	}
	if primary != Main {
		return result, nil
	}
	rich := s.Mode == EchoJSON || s.Mode == "TTML"
	if wordEdit && s.blocked[Word] && (s.Mode == Separated || s.Mode == "SRT" || s.Mode == "VTT") && s.lrc(Word, true) != "" {
		return nil, errors.New("原逐字轨未对齐，请选择增强 LRC 或 ECHO JSON 保存新逐字时间，原轨会保留")
	}
	for _, lane := range lanes[1:] {
		if s.blocked[lane] || !s.changed(lane) && (s.Mode == s.initialMode || len(s.tags[lane]) != 0) {
			continue
		}
		if rich && len(s.tags[lane]) == 0 {
			continue
		}
		if lane == Word && (s.Mode == "增强 LRC" || s.Mode == "YRC" || s.Mode == "KRC" || s.Mode == "QRC") && len(s.tags[Word]) == 0 {
			continue
		}
		put(lane, s.lrc(lane, lane == Word))
	}
	// Standard LRC cannot express explicit line ends, singers or harmonies.
	// Keep an ECHO document alongside it so no timing edits are discarded.
	keepEcho := s.root != nil || tagValue(s.tags, "LYRICS:ECHO") != "" && s.Key == "LYRICS:ECHO"
	for _, c := range s.Cues {
		if c.End > 0 || c.Agent != "" || c.Part != "" || c.AgentName != "" || c.Backing != "" || strings.Contains(c.Text, "\n") {
			keepEcho = true
			break
		}
	}
	if s.Mode != EchoJSON && keepEcho || s.Mode == EchoJSON && s.root != nil && tagValue(s.tags, "LYRICS:ECHO") != "" {
		if s.root == nil && tagValue(s.tags, "LYRICS:ECHO") != "" {
			return nil, errors.New("存在另一份未对齐的 ECHO 原稿，请先单独导出或使用 ECHO JSON 作为主轨")
		}
		out, e := s.Echo()
		if errors.Is(e, ErrEchoLimit) && s.Mode == "TTML" && s.root == nil {
			// A standalone TTML can keep timing and roles without a second copy.
			if check, err := ttmlCues(text); err == nil && slices.EqualFunc(check, s.Cues, equalTTML) {
				return result, nil
			}
		}
		if e != nil {
			return nil, e
		}
		put("LYRICS:ECHO", out)
	}
	return result, nil
}

// ReplaceMain rebuilds the editable rows, keeping the previous audio tags
// as the comparison base. The caller chooses when to apply the result.
func (s *Sheet) ReplaceMain(raw string) (*Sheet, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("原文不能为空")
	}
	m := map[string][]string{Main: {raw}}
	for _, k := range []string{"TITLE", "ARTIST", "ALBUM"} {
		m[k] = s.tags[k]
	}
	next, e := OpenSheet(m, s.Duration, Main)
	if e != nil {
		return nil, e
	}
	next.Key = s.Key
	if strings.HasPrefix(next.Key, "SYLT:") {
		next.Mode = Separated
	}
	next.tags = s.tags
	next.base = s.base
	next.initialMode = s.initialMode
	for _, k := range lanes[1:] {
		if s.blocked[k] {
			next.blocked[k] = true
			continue
		}
		if next.lrc(k, k == Word) != "" {
			continue
		}
		v := s.lrc(k, k == Word)
		if v == "" {
			continue
		}
		if err := next.Attach(k, v, false); err != nil {
			if s.changed(k) {
				return nil, fmt.Errorf("有未应用的附加轨无法对齐，请先导出 · %w", err)
			}
			next.blocked[k] = true
		}
	}
	next.updateNotes()
	next.imported = true
	return next, nil
}
