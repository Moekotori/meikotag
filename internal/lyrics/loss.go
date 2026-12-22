package lyrics

import "strings"

// Losses describes features actually in use that a single exported file
// cannot carry. Split embedded tracks and a preserved source are handled
// separately by Patch.
func (s *Sheet) Losses(mode string) []string {
	var times, ends, words, lanes, voices, parts, multiline bool
	for _, c := range s.Cues {
		times = times || c.Start >= 0
		ends = ends || c.End > 0
		words = words || len(c.Words) > 0
		lanes = lanes || c.Translation != "" || c.Roman != "" || c.Kana != ""
		voices = voices || c.Agent != "" || c.Backing != ""
		parts = parts || c.Part != "" || c.AgentName != ""
		multiline = multiline || strings.Contains(c.Text, "\n")
	}
	var lost []string
	add := func(condition bool, what string) {
		if condition {
			lost = append(lost, what)
		}
	}
	lrc := mode == Separated || mode == "LRC" || mode == "增强 LRC"
	add(mode == "TXT" && times, "行时间")
	add((lrc || mode == "TXT") && ends, "独立行尾")
	add(words && (mode == "LRC" || mode == Separated || mode == "SRT" || mode == "VTT" || mode == "TXT"), "逐字时间")
	add(lrc && multiline, "行内换行")
	rich := mode == EchoJSON || mode == "TTML"
	add(!rich && lanes, "翻译、罗马音或假名")
	add(!rich && voices, "演唱者或和声")
	add(mode != EchoJSON && parts, "人物名或段落")
	add(s.Source == "TTML", "原 TTML 的布局和专用标记")
	add(s.root != nil && mode != EchoJSON, "ECHO 扩展信息")
	return lost
}

// Named LRC tracks cannot borrow the main track's ECHO sidecar. Do not
// silently accept an edit which would disappear on reopening the track.
func (s *Sheet) NamedLoss() string {
	if s.Key == Main || s.Key == Word || s.Key == "LYRICS:ECHO" || s.Mode == EchoJSON {
		return ""
	}
	sylt := strings.HasPrefix(s.Key, "SYLT:")
	simple := s.Mode == Separated || s.Mode == "增强 LRC" || s.Mode == "LRC" || sylt
	var reasons []string
	for i, c := range s.Cues {
		var old Cue
		if i < len(s.base) {
			old = s.base[i]
		}
		if simple && c.End != old.End && (c.End > 0 || old.End > 0) {
			reasons = append(reasons, "行尾时间")
			break
		}
		if sylt {
			for j, w := range c.Words {
				// Segmentation infers ends from the next event. SYLT can
				// reproduce those solely from the sequence of starts.
				inferred := s.EndAt(i)
				if j+1 < len(c.Words) {
					inferred = c.Words[j+1].Start
				}
				if w.End > 0 && w.End != inferred && (j >= len(old.Words) || w.End != old.Words[j].End) {
					reasons = append(reasons, "逐字结束时间")
					break
				}
			}
			if len(reasons) > 0 {
				break
			}
		}
	}
	if !sylt && s.Mode == Separated && s.changed(Word) {
		reasons = append(reasons, "逐字时间")
	}
	if s.Mode != "TTML" && (s.changed(Trans) || s.changed(Roman) || s.changed(Kana)) {
		reasons = append(reasons, "附加语言")
	}
	if s.Mode != "TTML" {
		for i, c := range s.Cues {
			var old Cue
			if i < len(s.base) {
				old = s.base[i]
			}
			if c.Agent != old.Agent || c.AgentName != old.AgentName || c.Part != old.Part || c.Backing != old.Backing {
				reasons = append(reasons, "演唱信息")
				break
			}
		}
	}
	return strings.Join(reasons, "、")
}
