package uiapp

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

type previewSource struct{ key, path string }

func (src previewSource) label() string {
	if src.path != "" {
		return filepath.Base(src.path)
	}
	if src.key != "" {
		return lyricName(src.key)
	}
	return "选择歌词"
}

// File choices are local to this view. Previewing a sidecar must never
// stage a tag edit or change the track targeted by the editor.
func (a *App) previewLyrics(e *editor) {
	tags := e.allTags()
	keys := slices.DeleteFunc(tags.LyricsKeys(), func(k string) bool { return tags.First(k) == "" })
	choice := ui.NewSignal(previewSource{})
	source := ui.NewMemo(func() previewSource {
		if src := choice.Get(); src != (previewSource{}) {
			return src
		}
		if k := e.lyricKey.Get(); tags.First(k) != "" {
			return previewSource{key: k}
		}
		if len(keys) > 0 {
			return previewSource{key: keys[0]}
		}
		files := e.sidecars.Get()
		for _, path := range files {
			if lyrics.CompanionIn(path, files) == lyrics.Main {
				return previewSource{path: path}
			}
		}
		return previewSource{path: firstValue(files)}
	})
	choose := func() {
		if path := a.chooseFile("预览歌词文件", lyrics.Extensions); path != "" {
			choice.Set(previewSource{path: path})
		}
	}
	ui.Column().Style(grow, s.Padding(12, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.NoShrink(true), s.Gap(6)).Children(func() {
			ui.Button("").Label("预览来源").Style(button, grow, s.Height(32)).Children(func() {
				icon("captions", 16).Style(s.TextColor(blue))
				ui.Text(func() string { return source.Get().label() }).Style(label, grow, s.FontSize(13))
				icon("chevron-down", 14)
			}).Menu(func(m *ui.Menu) {
				for _, key := range keys {
					src := previewSource{key: key}
					m.Item(src.label()).Radio(source.Peek() == src).OnClick(func() { choice.Set(src) })
				}
				for _, path := range e.sidecars.Peek() {
					src := previewSource{path: path}
					m.Item(src.label()).Radio(source.Peek() == src).OnClick(func() { choice.Set(src) })
				}
				m.Item("选择其他歌词文件…").OnClick(choose)
			})
			tool("folder-open", "预览本地歌词文件", choose)
			action("", "返回编辑", ghost, func() { a.tab.Set("lyrics") }).Style(smallStyle, s.TextColor(blue))
		})
		ui.DynamicOn(source.Get, func(src previewSource) {
			if src == (previewSource{}) {
				previewMessage("暂无歌词，可选择本地歌词文件试听")
				return
			}
			wordFile := lyrics.PreviewWordFile(src.path, e.sidecars.Get())
			result := ui.NewAsync(nil, func(ctx context.Context, _ struct{}) (*lyricPreview, error) {
				raw := tags.First(src.key)
				if src.path != "" {
					doc, err := lyrics.Open(src.path, "")
					if err != nil {
						return nil, err
					}
					raw = doc.Text
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				var words string
				if src.key == lyrics.Main {
					words = cmp.Or(tags.First(lyrics.Word), tags.First("LYRICS:ECHO"))
				} else if wordFile != "" {
					// A broken optional track should not hide a readable original.
					if doc, err := lyrics.Open(wordFile, ""); err == nil {
						words = doc.Text
					}
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				return newLyricPreview(lyrics.PreviewCues(raw, words)), nil
			})
			ui.Errored(func(err error, _ func()) { previewMessage(err.Error()) }, func() {
				ui.Loading(func() { previewMessage("正在读取歌词…") }, func() {
					ui.DynamicOn(result.Get, a.previewRows)
				})
			})
		})
	})
}

func previewMessage(message string) {
	ui.Column().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Padding(12)).Children(func() {
		ui.Text(message).Style(s.TextColor(muted), s.TextAlign(s.Center))
	})
}

type lyricPreview struct {
	lines []previewCue
	edges []int64
}

type previewCue struct {
	lyrics.Line
	words []previewWord
}

type previewWord struct {
	start, end int64
	from, to   int // byte range in the original text
}

// Match in reading order so repeated words, spaces and punctuation keep
// their exact positions. Never search the appended translation for a word.
func previewWords(c lyrics.Cue) []previewWord {
	words := make([]previewWord, 0, len(c.Words))
	pos := 0
	for _, w := range c.Words {
		text := strings.TrimSpace(w.Text)
		if text == "" {
			continue
		}
		offset := strings.Index(c.Text[pos:], text)
		if offset < 0 {
			return nil
		}
		from := pos + offset
		pos = from + len(text)
		if w.Start < 0 {
			continue
		}
		if n := len(words); n > 0 {
			prev := &words[n-1]
			if w.Start < prev.start {
				return nil
			}
			if w.Start == prev.start {
				prev.to, prev.end = pos, max(prev.end, w.End)
				continue
			}
		}
		words = append(words, previewWord{w.Start, w.End, from, pos})
	}
	return words
}

func (l previewCue) wordAt(ms int64) int {
	if ms < l.Start || l.End > 0 && ms >= l.End {
		return -1
	}
	i := sort.Search(len(l.words), func(i int) bool { return l.words[i].start > ms }) - 1
	if i >= 0 && l.words[i].end > l.words[i].start && ms >= l.words[i].end {
		return -1
	}
	return i
}

// Resolve missing line ends once. Equal starts share the next distinct
// start, while explicit subtitle ends can overlap or leave a silent gap.
func newLyricPreview(cues []lyrics.Cue) *lyricPreview {
	p := &lyricPreview{}
	lines := make([]previewCue, len(cues))
	for i, c := range cues {
		if c.Text == "" && len(c.Words) > 0 {
			c.Text = lyrics.WordText(c.Words)
		}
		words := previewWords(c)
		if c.Start < 0 && len(words) > 0 {
			c.Start = words[0].start
		}
		text := c.Text
		for _, sub := range []string{c.Translation, c.Roman} {
			if sub != "" {
				text += "\n" + sub
			}
		}
		lines[i] = previewCue{lyrics.Line{Text: text, Start: c.Start, End: c.End}, words}
	}
	slices.SortStableFunc(lines, func(a, b previewCue) int { return cmp.Compare(a.Start, b.Start) })
	var next int64
	for i := len(lines) - 1; i >= 0; i-- {
		l := &lines[i]
		if l.Start < 0 {
			break
		}
		if i+1 < len(lines) && lines[i+1].Start > l.Start {
			next = lines[i+1].Start
		}
		if l.End <= l.Start {
			l.End = next
		}
	}
	p.lines = slices.DeleteFunc(lines, func(l previewCue) bool { return strings.TrimSpace(l.Text) == "" })
	for _, l := range p.lines {
		if l.Start >= 0 {
			p.edges = append(p.edges, l.Start)
			if l.End > 0 {
				p.edges = append(p.edges, l.End)
			}
			for _, w := range l.words {
				if w.start > l.Start && (l.End == 0 || w.start < l.End) {
					p.edges = append(p.edges, w.start)
				}
				if w.end > w.start && w.end > l.Start && (l.End == 0 || w.end < l.End) {
					p.edges = append(p.edges, w.end)
				}
			}
		}
	}
	slices.Sort(p.edges)
	p.edges = slices.Compact(p.edges)
	return p
}

func (p *lyricPreview) at(ms int64) int64 {
	i := sort.Search(len(p.edges), func(i int) bool { return p.edges[i] > ms })
	if i == 0 {
		return -1
	}
	return p.edges[i-1]
}

func (a *App) previewRows(p *lyricPreview) {
	if len(p.lines) == 0 {
		previewMessage("没有可预览的歌词行")
		return
	}
	ids := make([]int, len(p.lines))
	for i := range ids {
		ids[i] = i
	}
	a.player.preview = p
	if a.player.playing.Peek() {
		a.player.tick()
	}
	ui.OnCleanup(func() {
		if a.player.preview == p {
			a.player.preview = nil
		}
	})
	clock := ui.NewMemo(func() int64 { return p.at(a.player.ms.Get()) })
	// Explicit vertical padding keeps rounded backgrounds inside the word's width.
	wordStyle := s.Of(s.Background(cobalt), s.TextColor(onAccent), s.Padding(1, 0), s.Radius(3))
	list := ui.List(ids, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		l := p.lines[i]
		now := ui.NewMemo(func() bool {
			at := clock.Get()
			return l.Start >= 0 && at >= l.Start && (l.End == 0 || at < l.End)
		}).Get
		row := ui.Column().Style(s.Padding(12, 16), s.Radius(7), s.When(now, s.Background(tint)), wash)
		if l.Start >= 0 {
			row.Style(s.Cursor(s.CursorPointer), s.Hover(s.Background(hover))).
				Tooltip("跳到 " + lyrics.Time(l.Start)).OnClick(func() { a.player.seek(l.Start) })
		}
		row.Children(func() {
			selectionMark(now, 10)
			textStyle := s.Of(s.FontSize(17), s.FontWeight(s.Medium), s.LineHeight(1.5), s.TextColor(body))
			if len(l.words) == 0 {
				ui.Text(l.Text).Style(textStyle, s.When(now, s.TextColor(blue)), wash)
				return
			}
			// At most three spans, with identical text and font metrics.
			// Only the visible line whose active word changed needs new paint.
			active := ui.NewMemo(func() int {
				if !now() {
					return -1
				}
				return l.wordAt(clock.Get())
			})
			ui.Spans(func() []ui.Span {
				j := active.Get()
				if j < 0 {
					return []ui.Span{{Text: l.Text}}
				}
				w := l.words[j]
				return []ui.Span{
					{Text: l.Text[:w.from]},
					{Text: l.Text[w.from:w.to], Style: wordStyle},
					{Text: l.Text[w.to:]},
				}
			}).Style(textStyle)
		})
	}).EstimatedRowHeight(50).Overscan(2)
	list.Style(grow).Label("歌词预览")
	if len(p.edges) == 0 {
		ui.Text("没有时间戳，可手动滚动查看").Style(caption)
		return
	}
	ui.Watch(func() int {
		at := clock.Get()
		i := sort.Search(len(p.lines), func(i int) bool { return p.lines[i].Start > at })
		return max(0, i-1)
	}, func(i, _ int) { revealCue(list, i) })
}
