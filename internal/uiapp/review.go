package uiapp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

// An empty tag name is not a valid field. Use it for the cover without
// claiming a valid custom tag such as "COVER".
const coverChange = ""

func coverDescription(raw []byte, embedded bool) string {
	if len(raw) == 0 {
		if embedded {
			return "已有内嵌图片"
		}
		return "无封面"
	}
	if mime, cfg, err := media.CoverInfo(raw); err == nil {
		return fmt.Sprintf("%s  ·  %d × %d  ·  %s", strings.ToUpper(strings.TrimPrefix(mime, "image/")), cfg.Width, cfg.Height, bytesLabel(int64(len(raw))))
	}
	return bytesLabel(int64(len(raw)))
}

// When a single timestamp near the end of a lyric changes, showing the
// opening line twice makes the comparison useless. Keep the first edit
// visible, without materializing an entire long lyric as runes.
func compareText(old, next string) (string, string) {
	i := 0
	for i < min(len(old), len(next)) && old[i] == next[i] {
		i++
	}
	at := strings.LastIndexByte(old[:i], '\n') + 1
	lineNum := strings.Count(old[:at], "\n") + 1
	start := max(at, i-22)
	for start < i && !utf8.RuneStart(old[start]) {
		start++
	}
	snippet := func(v string) string {
		if v == "" {
			return "空白"
		}
		if start >= len(v) {
			return "（末尾）"
		}
		line, rest, split := strings.Cut(v[start:], "\n")
		if split && start+len(line) == i {
			// A newline inserted after an otherwise unchanged last line
			// would show two identical values without its following text.
			after, _, _ := strings.Cut(rest, "\n")
			line += "↵ " + after[:min(180, len(after))]
		}
		if len(line) > 180 {
			end := 180
			for !utf8.RuneStart(line[end]) {
				end--
			}
			line = line[:end] + "…"
		}
		if n := len(strings.TrimRight(line, " \t")); n < len(line) {
			line = line[:n] + strings.NewReplacer(" ", "·", "\t", "⇥").Replace(line[n:])
		}
		line = strings.ReplaceAll(line, "\r", "␍")
		if at != start {
			line = "…" + line
		}
		if lineNum > 1 {
			line = fmt.Sprintf("第 %d 行\n%s", lineNum, line)
		}
		return line
	}
	return snippet(old), snippet(next)
}

// Use the exact artwork embedded when editing began, even if another
// application has since replaced the file. Decode a cache miss off the UI.
func (a *App) originalArtwork(e *editor) *ui.Signal[*ui.Bitmap] {
	key := artKey{e.record.Path, e.record.Stamp}
	b, found := a.thumbs.lookup(key)
	art := ui.NewSignal(b)
	if found || len(e.record.Cover) == 0 {
		return art
	}
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	go func() {
		thumb := a.thumbs.small.decode(ctx, e.record.Cover, thumbEdge, thumbEntries)
		if ctx.Err() == nil {
			a.c.Post(func() {
				if ctx.Err() == nil {
					a.thumbs.remember(key, thumb)
					art.Set(thumb)
				}
			})
		}
	}()
	return art
}

func (a *App) reviewDraft(e *editor, panel ui.Element, close func()) {
	keys := slices.Sorted(maps.Keys(e.patch.Tags))
	slices.SortStableFunc(keys, func(k, l string) int { return priorityField(k) - priorityField(l) })
	if e.patch.ChangeCover {
		keys = append(keys, coverChange)
	}
	pending := ui.NewSet[string]()
	full := ui.NewSignal[*lyricComparison](nil)
	lyricRows := 0
	for _, k := range keys {
		if media.IsLyrics(k) {
			lyricRows++
		}
	}
	revision := e.fields.Peek()
	panel.Style(s.Width(730), s.MaxWidth(s.Percent(92)), s.Height(min(560, 211+len(keys)*75+lyricRows*33)), s.MaxHeight(s.Percent(87)), s.Padding(22), s.Gap(12), s.Radius(10), enter)
	ui.DialogFor(full, func(v *lyricComparison, panel ui.Element) {
		v.show(panel, func() { full.Set(nil) })
	})
	dialogTitle("pen-line", "检查修改", close)
	ui.Text(e.record.DisplayTitle() + "  ·  " + count(len(keys)) + " 项未保存").Style(label).Tooltip(e.record.Path)
	cols := s.Of(s.Padding(0, 10), s.Gap(14), s.NoShrink(true))
	ui.Row().Style(cols, s.Height(32), rowline).Children(func() {
		ui.Text("字段").Style(caption, s.Width(139))
		ui.Text("文件中的值").Style(caption, grow)
		ui.Text("当前草稿").Style(caption, grow)
	})
	ui.ScrollView().Style(grow).Children(func() {
		for _, key := range keys {
			name := fieldName(key)
			var lyric *lyricComparison
			var old, next string
			if key == coverChange {
				name = "封面"
				old = coverDescription(e.record.Cover, e.record.HasCover)
				next = coverDescription(e.art(), false)
				if e.patch.Pictures != nil {
					next = gallerySummary(e.patch.Pictures)
				}
			} else if media.IsLyrics(key) {
				lyric = &lyricComparison{name, fieldText(key, e.record.Tags[key]), fieldText(key, e.patch.Tags[key])}
				old, next = lyric.excerpt()
			} else {
				old, next = compareText(fieldText(key, e.record.Tags[key]), fieldText(key, e.patch.Tags[key]))
			}
			checked := func() bool { return pending.Has(key) }
			ui.Row().Style(cols, s.Height(70), s.Cursor(s.CursorPointer), s.Radius(5), s.Hover(s.Background(soft)), s.When(checked, s.Background(tint)), wash).
				Role(ui.RoleCheckBox).Label("还原 " + name).Checked(checked).Focusable().OnClick(func() { pending.Toggle(key) }).Children(func() {
				ui.Row().Style(s.Width(139), s.Gap(8)).Children(func() {
					ui.DynamicOn(checked, func(on bool) {
						if on {
							icon("square-check", 17).Style(s.TextColor(blue), appear)
						} else {
							icon("square", 17).Style(s.TextColor(muted))
						}
					})
					ui.Text(name).Style(label, grow).Tooltip(first(key, name))
				})
				cell := func(text string, color s.Color, image *ui.Signal[*ui.Bitmap]) {
					ui.Row().Style(grow, s.Gap(9)).Children(func() {
						if image != nil {
							ui.DynamicOn(image.Get, func(b *ui.Bitmap) { albumImage(b, 48, 4) })
						}
						ui.Text(text).Style(grow, s.FontSize(13), s.TextColor(color), s.MaxLines(3), s.LineHeight(1.45)).Tooltip(text)
					})
				}
				if key == coverChange {
					cell(old, muted, a.originalArtwork(e))
					cell(next, blue, e.cover)
				} else {
					cell(old, muted, nil)
					cell(next, blue, nil)
				}
			})
			if lyric != nil {
				ui.Row().Style(s.Padding(0, 10, 3, 163), s.NoShrink(true)).Children(func() {
					action("file-text", "查看"+name+"全文", ghost, func() { full.Set(lyric) }).Style(smallStyle, s.TextColor(blue))
				})
			}
		}
	})
	ui.Row().Style(s.Gap(10), before, s.Padding(13, 0, 0, 0), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			if pending.Len() == 0 {
				if a.showTips() {
					return "只勾选要还原的项。核对完点「继续编辑」，再保存。"
				}
				return "勾选要还原的字段，其他修改会保留。"
			}
			return "将还原 " + count(pending.Len()) + " 项，原文件保持不变。"
		}).Style(caption, grow)
		action("", "继续编辑", button, close)
		action("rotate-ccw", "还原所选", primary, func() {
			close()
			if a.current.Peek() != e || e.fields.Peek() != revision || a.writing.Peek() {
				a.c.Toast("草稿已变化，请重新检查修改")
				return
			}
			for _, k := range pending.PeekKeys() {
				if k == coverChange {
					e.patch.ChangeCover = false
					e.patch.Cover = nil
					e.patch.Pictures = nil
					a.thumbs.showActive(e)
				} else {
					delete(e.patch.Tags, k)
				}
			}
			a.changed(e)
			e.version.Update(inc)
			a.afterRestore(e.record.ID)
		}).Disabled(func() bool { return pending.Len() == 0 })
	})
}
