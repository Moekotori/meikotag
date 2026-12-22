package lyrics

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-text/typesetting/segmenter"

	"meikotag/internal/lazyregexp"
)

var editTime = lazyregexp.New(`^(?:(\d{1,3}):)?(\d{1,5}):([0-5]?\d)(?:[.,:](\d{1,3}))?$`)

// ReadTime accepts a clock or integer milliseconds. No arbitrary text
// should ever turn into a valid 00:00 stamp.
func ReadTime(raw string) (int64, error) {
	v := strings.Trim(strings.TrimSpace(raw), "[]<>")
	if m := editTime.FindStringSubmatch(v); m != nil && (m[1] == "" || number(m[2]) < 60) {
		return number(m[1])*3600000 + number(m[2])*60000 + number(m[3])*1000 + number((m[4] + "000")[:3]), nil
	}
	if n, e := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(v, "ms")), 10, 64); e == nil && n >= 0 && n < 6_000_000_000 {
		return n, nil
	}
	return 0, errors.New("请输入分:秒.毫秒或整数毫秒")
}
func (c Cue) Shift(delta int64) (Cue, error) {
	if c.Start < 0 {
		return c, errors.New("请先给这一行打轴")
	}
	if c.Start+delta < 0 || c.Start+delta >= 6_000_000_000 {
		return c, errors.New("偏移后的时间超出范围")
	}
	c.Start += delta
	if c.End > 0 {
		c.End += delta
	}
	c.Words = slices.Clone(c.Words)
	for i, w := range c.Words {
		if w.Start >= 0 {
			c.Words[i].Start = max(0, w.Start+delta)
		}
		if w.End > 0 {
			c.Words[i].End = max(0, w.End+delta)
		}
	}
	return c, nil
}
func (s *Sheet) Shift(from, to int, delta int64) error {
	if from < 0 || to <= from || to > len(s.Cues) {
		return errors.New("请选择有效的行范围")
	}
	out := slices.Clone(s.Cues[from:to])
	changed := false
	for i, c := range out {
		if c.Start < 0 {
			continue
		}
		next, e := c.Shift(delta)
		if e != nil {
			return fmt.Errorf("第 %d 行 · %w", i+from+1, e)
		}
		out[i] = next
		changed = true
	}
	if !changed {
		return errors.New("所选行还没有时间戳")
	}
	copy(s.Cues[from:to], out)
	return nil
}

// A beat consists of grapheme clusters. Joined emoji, combining accents,
// punctuation, and the spaces following a word remain intact.
func Pieces(text string, letters bool) []string {
	var seg segmenter.Segmenter
	seg.Init([]rune(text))
	it := seg.GraphemeIterator()
	var out []string
	var part strings.Builder
	joined := false
	for it.Next() {
		g := it.Grapheme().Text
		r := g[0]
		latin := !letters && (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unicode.In(r, unicode.Han, unicode.Katakana, unicode.Hiragana, unicode.Hangul)
		if !unicode.IsSpace(r) && !unicode.IsPunct(r) && part.Len() > 0 && (!joined || !latin) {
			out = append(out, part.String())
			part.Reset()
		}
		part.WriteString(string(g))
		joined = latin
	}
	if part.Len() > 0 {
		out = append(out, part.String())
	}
	return out
}
func Distribute(parts []string, start, end int64) []Beat {
	result := make([]Beat, len(parts))
	n := int64(len(parts))
	for i, v := range parts {
		b := Beat{Text: v, Start: -1}
		if start >= 0 && end-start >= n {
			b.Start = start + int64(i)*(end-start)/n
			b.End = start + int64(i+1)*(end-start)/n
		}
		result[i] = b
	}
	return result
}
func WordText(words []Beat) string {
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w.Text)
	}
	return b.String()
}

// Keep the original beat boundaries for ordinary character corrections.
// An insertion or deletion affects only the words touching that edit.
func retouch(in []Beat, text string) []Beat {
	if WordText(in) == text {
		return in
	}
	if text == "" {
		return nil
	}
	lo, hi := 0, len(in)
	rest := text
	for lo < hi && strings.HasPrefix(rest, in[lo].Text) {
		rest = strings.TrimPrefix(rest, in[lo].Text)
		lo++
	}
	for hi > lo && strings.HasSuffix(rest, in[hi-1].Text) {
		hi--
		rest = strings.TrimSuffix(rest, in[hi].Text)
	}
	out := slices.Clone(in[:lo])
	if rest != "" {
		if hi > lo {
			pieces := Pieces(rest, true)
			if len(pieces) == hi-lo {
				for i, v := range pieces {
					w := in[lo+i]
					w.Text = v
					out = append(out, w)
				}
			} else {
				w := in[lo]
				w.Text = rest
				w.End = in[hi-1].End
				out = append(out, w)
			}
		} else if len(out) > 0 {
			out[len(out)-1].Text += rest
		} else if hi < len(in) {
			w := in[hi]
			w.Text = rest + w.Text
			out = append(out, w)
			hi++
		}
	}
	return append(out, in[hi:]...)
}

func (s *Sheet) Segment(i int, letters bool, position int64) error {
	c := &s.Cues[i]
	if strings.TrimSpace(c.Text) == "" {
		return errors.New("请先填写这一行的原文")
	}
	if utf8.RuneCountInString(c.Text) > 8000 {
		return errors.New("单行过长，请先拆行")
	}
	parts := Pieces(c.Text, letters)
	if len(parts) > 1024 {
		return errors.New("单行最多拆成 1024 个时间点，请先拆行")
	}
	t := c.Start
	if t < 0 {
		t = position
	}
	end := s.EndAt(i)
	if end <= t {
		end = t + 4000
		if i+1 < len(s.Cues) && s.Cues[i+1].Start > t {
			end = s.Cues[i+1].Start
		}
		if s.Duration > t {
			end = min(end, s.Duration)
		}
	}
	if end-t < int64(len(parts)) {
		return errors.New("当前行的时间太短，请调整结束时间")
	}
	c.Start = t
	c.Words = Distribute(parts, t, end)
	return nil
}

func (c *Cue) StampWord(i int, ms int64) error {
	if i < 0 || i >= len(c.Words) {
		return errors.New("请先划分歌词")
	}
	if ms < 0 || i > 0 && c.Words[i-1].Start >= ms {
		return errors.New("当前时间需要晚于上一个字")
	}
	words := slices.Clone(c.Words)
	if i == 0 {
		c.Start = ms
	} else {
		words[i-1].End = ms
	}
	words[i].Start = ms
	// A slow tap may have crossed the predicted next beat. Reflow only
	// the unstamped tail. Never move the earlier taps.
	end := max(c.End, words[len(words)-1].End)
	if words[i].End <= ms || i+1 < len(words) && words[i+1].Start <= ms {
		n := int64(len(words) - i)
		if end-ms < n {
			end = ms + n*200
		}
		for j := i; j < len(words); j++ {
			words[j].Start = ms + int64(j-i)*(end-ms)/n
			words[j].End = ms + int64(j-i+1)*(end-ms)/n
		}
		if c.End > 0 && c.End < end {
			c.End = end
		}
	}
	c.Words = words
	return nil
}
func (c *Cue) JoinWord(i int) error {
	if i < 0 || i+1 >= len(c.Words) {
		return errors.New("已是最后一个字")
	}
	w := c.Words[i]
	w.Text += c.Words[i+1].Text
	w.End = c.Words[i+1].End
	c.Words = slices.Replace(slices.Clone(c.Words), i, i+2, w)
	c.Text = WordText(c.Words)
	return nil
}
func (c *Cue) SplitWord(i, pos int) error {
	if i < 0 || i >= len(c.Words) {
		return errors.New("请先选择要拆开的词")
	}
	w := c.Words[i]
	parts, e := cutGrapheme(w.Text, pos)
	if e != nil {
		return e
	}
	finish := c.WordEnd(i, c.End)
	if finish <= 0 {
		finish = w.Start + 400
	}
	if finish-w.Start < 2 {
		return errors.New("当前字词时间太短，无法拆开")
	}
	c.Words = slices.Replace(slices.Clone(c.Words), i, i+1, Distribute(parts, w.Start, finish)...)
	return nil
}
func cutGrapheme(text string, pos int) ([]string, error) {
	r := []rune(text)
	if pos > 0 && pos < len(r) {
		var seg segmenter.Segmenter
		seg.Init(r)
		it := seg.GraphemeIterator()
		for it.Next() {
			if it.Grapheme().Offset == pos {
				return []string{string(r[:pos]), string(r[pos:])}, nil
			}
		}
	}
	return nil, errors.New("把光标放在两个字之间再拆分")
}
func (s *Sheet) Split(i, pos int) error {
	c := s.Cues[i]
	parts, err := cutGrapheme(c.Text, pos)
	if err != nil {
		return err
	}
	tail := Cue{Text: parts[1], Start: -1, End: c.End, Agent: c.Agent, AgentName: c.AgentName, Part: c.Part}
	c.Text = parts[0]
	if c.Start >= 0 {
		dur := s.EndAt(i) - c.Start
		if dur <= 1 {
			return errors.New("当前行时间太短，无法拆分")
		}
		tail.Start = c.Start + max(1, min(dur-1, dur*int64(pos)/int64(utf8.RuneCountInString(s.Cues[i].Text))))
	}
	c.End = 0
	if len(c.Words) > 0 && WordText(c.Words) == s.Cues[i].Text {
		offset := 0
		for j, w := range c.Words {
			if pos > offset && pos < offset+utf8.RuneCountInString(w.Text) {
				if err := c.SplitWord(j, pos-offset); err != nil {
					return err
				}
				c.Text = parts[0]
			}
			offset += utf8.RuneCountInString(c.Words[j].Text)
			if offset == pos {
				tail.Words = slices.Clone(c.Words[j+1:])
				c.Words = slices.Clone(c.Words[:j+1])
				if len(tail.Words) > 0 {
					tail.Start = tail.Words[0].Start
				}
				break
			}
		}
	} else {
		c.Words = nil
	}
	s.Cues = slices.Replace(s.Cues, i, i+1, c, tail)
	return nil
}
func (s *Sheet) Join(i int) error {
	if i+1 >= len(s.Cues) {
		return errors.New("已是最后一行")
	}
	c, next := s.Cues[i], s.Cues[i+1]
	if c.Agent != next.Agent && next.Agent != "" {
		return errors.New("两行的演唱者不同，请先确认")
	}
	if next.Backing != "" || next.source != nil && len(next.source.fields["backgroundVocals"]) > 2 {
		return errors.New("下一行含和声，请在原稿中编辑")
	}
	if len(c.Words) != 0 || len(next.Words) != 0 {
		if len(c.Words) == 0 && c.Text != "" {
			c.Words = []Beat{{Text: c.Text, Start: c.Start, End: s.EndAt(i)}}
		}
		if len(next.Words) == 0 && next.Text != "" {
			next.Words = []Beat{{Text: next.Text, Start: next.Start, End: s.EndAt(i + 1)}}
		}
		c.Words = append(slices.Clone(c.Words), next.Words...)
	}
	c.Text += next.Text
	c.Translation += next.Translation
	c.Roman += next.Roman
	c.Kana += next.Kana
	c.End = next.End
	s.Cues = slices.Replace(s.Cues, i, i+2, c)
	return nil
}
