package uiapp

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
)

func (d *lyricDesk) view() {
	d.matches = ui.NewMemoFunc(d.matchRows, slices.Equal[[]int])
	d.top()
	ui.Row().Style(grow, s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(grow, d.a.wallFill(wallPage, paper), s.Padding(0, 19, 0, 20)).Children(func() {
			d.searchBar()
			if d.file == nil && d.main() {
				ui.Show(func() bool { d.tick.Get(); return !d.loaded }, func() { sidecarNotice(d.e, d.loadSidecars) })
			}
			d.rows()
			d.timeline()
		})
		ui.Column().Style(s.Width(s.Percent(35)), s.MinWidth(398), s.MaxWidth(620), s.BorderWidth(0, 0, 0, 1), s.BorderColor(line), d.a.wallFill(wallSidebar, paper), d.a.wallBorder()).Children(func() {
			d.side()
		})
	})
	d.bottom()
	ui.Dialog(d.replace, d.replaceDialog)
	ui.Dialog(d.adjust, d.adjustDialog)
	ui.DialogFor(d.importing, d.importDialog)
	ui.Dialog(d.sourceOpen, d.sourceDialog)
	ui.Watch(d.a.player.ms.Get, func(ms, _ int64) {
		idx := d.at(ms)
		d.playing.Set(idx)
		if d.follow.Peek() && d.a.player.playing.Peek() && idx >= 0 && idx != d.current.Peek() {
			d.selectRow(idx, false, true)
		}
	})
}

func (d *lyricDesk) top() {
	e := d.e
	ui.Row().Style(s.Height(70), s.Padding(0, 20), s.Gap(9), s.NoShrink(true), rowline, d.a.wallFill(wallPage, paper), d.a.wallBorder(), panelIn, s.When(func() bool { return d.a.c.Size().Get().Height < 740 }, s.Height(60))).Children(func() {
		tool("arrow-left", "返回曲库", d.back)
		vline(23).Style(s.Margin(0, 7))
		if d.file == nil {
			ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) { albumImage(b, 44, 4).Style(appear) })
		} else {
			icon("file-text", 27).Style(s.TextColor(blue))
		}
		ui.Column().Style(grow, s.Gap(3)).Children(func() {
			if d.file != nil {
				ui.Text(d.file.name()).Style(subhead, s.FontSize(17)).Tooltip(d.file.path)
				ui.Text(func() string { return d.file.encoding + "  ·  " + d.a.formatName(d.book.Source) }).Style(caption)
				return
			}
			ui.Text(e.track().DisplayTitle()).Style(subhead, s.FontSize(17)).Tooltip(e.record.Path)
			ui.DynamicOn(d.a.backup.Get, func(backup bool) {
				if !backup {
					ui.Text("备份已关闭").Style(caption, s.TextColor(amber))
					return
				}
				ui.Text(byline(e.track().Artist, e.track().Album)).Style(caption)
			})
		})
		tool("undo-2", keyText("撤销上一步  ·  Ctrl+Z"), func() { d.history(false) }).Disabled(func() bool { d.tick.Get(); return len(d.before) == 0 })
		tool("redo-2", keyText("重做  ·  Ctrl+Y"), func() { d.history(true) }).Disabled(func() bool { d.tick.Get(); return len(d.after) == 0 })
		vline(18)
		ui.DynamicOn(func() bool { return d.file == nil && d.a.c.Size().Get().Width < 1100 }, func(compact bool) {
			control := func(name, label string, click func()) ui.Element {
				if compact {
					return tool(name, label, click)
				}
				return action(name, label, ghost, click).Style(smallStyle)
			}
			if d.file == nil && d.main() {
				control("cloud-download", "补全歌词", func() { d.a.startMatch(match.OnlyLyrics) }).Style(s.TextColor(blue)).Tooltip(keyText("从网络匹配歌词  ·  Ctrl+M"))
			}
			tool("file-pen-line", "编辑源文或粘贴多行歌词", func() { d.sourceOpen.Set(true) }).Tooltip(keyText("编辑歌词源文  ·  Ctrl+E"))
			control("upload", "导入", nil).Menu(d.importMenu)
			control("download", "导出", nil).Menu(d.exportMenu)
		})
		if d.file != nil {
			action("", "另存为…", primary, d.saveSeparate).Tooltip(keyText("另存歌词文件  ·  Ctrl+S"))
			return
		}
		hint := "回到歌曲并保留更改  ·  Ctrl+Enter"
		if strings.HasPrefix(d.book.Key, "SYLT:") {
			tag("ID3 · SYLT", blue, soft)
			hint = "SYLT 只保留各行或各字的开始时间  ·  Ctrl+Enter"
		} else {
			d.formatPicker()
		}
		action("", "应用到草稿", button, func() { d.apply(false) }).Tooltip(keyText(hint)).
			Disabled(func() bool { d.tick.Get(); return !d.changed() || d.a.writing.Get() })
		action("", "保存当前歌曲", primary, func() { d.apply(true) }).Tooltip(keyText("同时保存这首歌的其他更改  ·  Ctrl+S")).
			Disabled(func() bool {
				d.tick.Get()
				e.fields.Get()
				return !d.changed() && e.patch.Empty() || d.a.writing.Get() || d.a.scanning.Get()
			})
	})
}

func (d *lyricDesk) formatPicker() {
	ui.Button("").Style(button, s.Gap(7)).Label("歌词保存格式").Tooltip("选择应用到歌曲的歌词格式").Children(func() {
		ui.Text(func() string { d.tick.Get(); return d.a.formatName(d.book.Mode) }).Style(s.NoWrap(true))
		icon("chevron-down", 14)
	}).Menu(func(m *ui.Menu) {
		for _, kind := range []string{lyrics.Separated, "增强 LRC", lyrics.EchoJSON, "TTML", "YRC", "QRC", "KRC", "SRT", "VTT"} {
			if kind == lyrics.EchoJSON && d.a.hideEcho.Peek() {
				continue
			}
			hint := map[string]string{lyrics.Separated: "原文、翻译与其他轨道分开存储", "增强 LRC": "原文中带逐字时间", lyrics.EchoJSON: "多轨合为 JSON，其他播放器可能显示源码", "TTML": "按时间行和逐字信息重新生成", "QRC": "明文", "KRC": "明文"}[kind]
			m.Item(kind).Subtitle(hint).Radio(kind == d.book.Mode).OnClick(func() {
				if kind == d.book.Mode {
					return
				}
				next := d.book.Clone()
				next.Mode = kind
				d.replaceSheet(next)
				d.mark(false, true)
			})
		}
	})
}
func (d *lyricDesk) searchBar() {
	wide := func() bool { return d.a.c.Size().Get().Width >= 1180 }
	ui.Row().Style(s.NoShrink(true), s.Height(70), s.Gap(6), s.When(func() bool { return d.a.c.Size().Get().Height < 740 }, s.Height(54))).Children(func() {
		ui.Text("歌词").Style(title, s.FontSize(25))
		ui.Text(func() string { d.tick.Get(); return fmt.Sprintf("%d 行", len(d.book.Cues)) }).Style(caption, s.NoShrink(true), s.Padding(5, 0, 0, 2))
		ui.Show(wide, func() {
			ui.Text(func() string { d.tick.Get(); return fmt.Sprintf("  ·  已打轴 %d", len(d.order)) }).Style(caption, s.Padding(5, 0, 0, 0))
		})
		ui.Spacer()
		ui.Row().Style(searchSurface, s.Width(s.Percent(43)), s.MinWidth(217), s.MaxWidth(395), s.Gap(5), s.Padding(0, 5, 0, 9)).Children(func() {
			icon("search", 15).Style(s.TextColor(muted))
			d.searchInput = ui.TextInput(d.search).Placeholder("查找原文、译文或读音").OnSubmit(func() { d.find(1) })
			d.searchInput.Label("查找歌词").Style(searchInput).OnShortcut(ui.Shift, ui.KeyEnter, func() { d.find(-1) }).
				OnShortcut(0, ui.KeyEscape, func() {
					if d.search.Peek() != "" {
						d.search.Set("")
						return
					}
					d.focusRow()
				})
			ui.Show(func() bool { return d.search.Get() != "" }, func() {
				empty := func() bool { return len(d.matches.Get()) == 0 }
				ui.Text(func() string {
					rows := d.matches.Get()
					if len(rows) == 0 {
						return "无匹配"
					}
					if i, found := slices.BinarySearch(rows, d.current.Get()); found {
						return fmt.Sprintf("%d / %d", i+1, len(rows))
					}
					return count(len(rows)) + " 行"
				}).Style(caption, figures, s.FontSize(12), s.NoShrink(true), s.When(empty, s.TextColor(amber)))
				for _, arrow := range []struct {
					icon, label, tip string
					dir              int
				}{{"chevron-up", "上一个匹配", "上一个匹配  ·  Shift+F3", -1}, {"chevron-down", "下一个匹配", "下一个匹配  ·  F3", 1}} {
					tool(arrow.icon, arrow.label, func() { d.find(arrow.dir) }).Style(s.Width(23), s.Height(26)).KeepFocus().Tooltip(arrow.tip).Disabled(empty)
				}
				tool("x", "清空歌词查找", func() { d.search.Set(""); d.searchInput.Focus() }).Style(s.Width(23), s.Height(26)).KeepFocus()
			})
		})
		tool("replace", keyText("查找和替换  ·  Ctrl+H"), func() { d.replace.Set(true) })
		tool("timer", "调整多行时间", func() { d.adjust.Set(true) }).Tooltip(keyText("调整多行时间  ·  Ctrl+Shift+J"))
		tool("plus", "在当前行后插入", d.insert)
		tool("ellipsis", "歌词操作", nil).Menu(func(m *ui.Menu) {
			m.Item("插入空行").OnClick(d.insert)
			m.Item("合并下一行").OnClick(d.join)
			m.Item("上移一行").OnClick(func() { d.reorder(-1) })
			m.Item("下移一行").OnClick(func() { d.reorder(1) })
			m.Item("按时间排序").OnClick(d.sort)
			m.Item("删除当前行").Danger().OnClick(d.remove)
		})
	})
	ui.DynamicOn(func() string { d.tick.Get(); return strings.Join(d.book.Notes, " · ") }, func(note string) {
		if note != "" {
			ui.Text(note).Style(caption, s.TextColor(amber), s.Padding(0, 0, 8, 0)).Tooltip(note)
		}
	})
}

func (d *lyricDesk) rows() {
	wide := func() bool { return d.a.c.Size().Get().Width >= 1280 }
	ui.Row().Style(s.Padding(0, 12), s.Gap(13), s.Height(34), s.NoShrink(true), rowline).Children(func() {
		ui.Text("#").Style(caption, s.Width(31))
		ui.Text("开始时间").Style(caption, s.Width(89))
		ui.Text("原文").Style(caption, grow)
		ui.Show(wide, func() { ui.Text("翻译").Style(caption, s.Width(s.Percent(31))) })
		ui.Text("逐字").Style(caption, s.Width(40), s.TextAlign(s.End))
	})
	ui.DynamicOn(func() int { d.tick.Get(); return len(d.book.Cues) }, func(n int) {
		ids := make([]int, n)
		for i := range ids {
			ids[i] = i
		}
		d.list = ui.List(ids, func(i int) int { return i }, func(i int, row ui.ListRow) {
			selected := func() bool { return d.current.Get() == i }
			now := func() bool { return d.playing.Get() == i && d.a.player.playing.Get() }
			data := func() lyrics.Cue { d.tick.Get(); return d.cue(i) }
			highlight := func() *ui.TextHighlight {
				return &ui.TextHighlight{Terms: func() []string { return []string{strings.TrimSpace(d.search.Get())} }, Color: matchMark}
			}
			ui.Row().Style(s.Height(62), s.Padding(0, 12), s.Gap(13), s.Radius(5), s.Cursor(s.CursorPointer), s.Hover(s.Background(mist)), d.a.rowFill(now, soft, ink.Alpha(.08)), d.a.rowFill(selected, tint, cobalt.Alpha(.16)), wash).
				Label(fmt.Sprintf("歌词第%d行", i+1)).OnClick(func() { d.list.Focus(); d.follow.Set(false); d.selectRow(i, true, false) }).Children(func() {
				selectionMark(selected, 16)
				ui.Box().Style(s.Width(31), s.NoShrink(true)).Children(func() {
					ui.Show(now, func() { icon("audio-lines", 16).Style(s.TextColor(blue), appear) }, func() { ui.Text(fmt.Sprintf("%02d", i+1)).Style(caption, s.When(selected, s.TextColor(blue))) })
				})
				ui.Text(func() string { return prettyTime(data().Start) }).Style(s.Width(89), figures, wash, s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(muted), s.NoShrink(true), s.When(selected, s.TextColor(blue)), s.When(func() bool { v := data(); return i > 0 && v.Start >= 0 && v.Start < d.cue(i-1).Start }, s.TextColor(amber)))
				ui.Column().Style(grow, s.Gap(4)).HighlightText(highlight()).Children(func() {
					ui.Text(func() string { return first(data().Text, "空行") }).Style(label, s.FontSize(16), s.TextColor(ink), s.FontWeight(s.Medium), wash, s.When(selected, s.TextColor(blue), s.FontWeight(s.Semibold)), s.When(now, s.TextColor(blue)), s.When(func() bool { return data().Text == "" }, s.TextColor(muted))).Tooltip(func() string { return data().Text })
					sub := func() string {
						c := data()
						if q := strings.ToLower(strings.TrimSpace(d.search.Get())); q != "" {
							if !wide() && strings.Contains(strings.ToLower(c.Translation), q) {
								return c.Translation
							}
							if strings.Contains(strings.ToLower(c.Kana), q) {
								return c.Kana
							}
							if strings.Contains(strings.ToLower(c.Roman), q) {
								return c.Roman
							}
						}
						if !wide() {
							return cmp.Or(c.Translation, c.Roman, c.Kana, c.AgentName)
						}
						return cmp.Or(c.Roman, c.Kana, c.Backing, c.AgentName, c.Part)
					}
					ui.Show(func() bool { return sub() != "" }, func() { ui.Text(sub).Style(caption) })
				})
				ui.Show(wide, func() {
					ui.Text(func() string { return data().Translation }).Style(label, s.FontSize(13.5), s.Width(s.Percent(31)), s.TextColor(muted)).Tooltip(func() string { return data().Translation }).HighlightText(highlight())
				})
				ui.Text(func() string {
					n := len(data().Words)
					if n == 0 {
						return "–"
					}
					return strconv.Itoa(n)
				}).Style(caption, s.Width(40), s.TextAlign(s.End), s.When(func() bool { return len(data().Words) > 0 }, s.TextColor(blue)))
			})
		}).RowHeight(62).Overscan(2)
		step := func(delta int) { d.follow.Set(false); d.selectRow(d.current.Peek()+delta, true, true) }
		d.list.Style(grow).Label("歌词时间轴").Focusable().
			OnShortcut(0, ui.KeyUp, func() { step(-1) }).OnShortcut(0, ui.KeyDown, func() { step(1) })
		if d.current.Peek() > 0 {
			d.visible(d.current.Peek())
		}
	})
}
func prettyTime(ms int64) string {
	if ms < 0 {
		return "—"
	}
	return lyrics.Time(ms)
}
func (d *lyricDesk) focusRow() {
	if d.list != nil && d.list.Valid() {
		d.list.Focus()
		d.visible(d.current.Peek())
	}
}

func (d *lyricDesk) jumpToRow() {
	if at, _ := d.bounds(); at >= 0 {
		d.a.player.seek(at)
	}
}

func (d *lyricDesk) toggleLoop() {
	if !d.loop.Peek() {
		from, to := d.bounds()
		if from < 0 || to <= from {
			d.a.c.Toast("请先标记当前行的时间")
			return
		}
		d.a.player.seek(from)
		d.follow.Set(false)
	}
	d.loop.Set(!d.loop.Peek())
}

func (d *lyricDesk) bottom() {
	p := d.a.player
	ui.Row().Style(before, s.NoShrink(true), d.a.wallFill(wallPlayer, mist), d.a.wallBorder(), s.Height(59), s.Gap(11), s.Padding(0, 19), s.Enter(s.Y(7)), glide).Children(func() {
		if d.file != nil {
			ui.DynamicOn(d.file.reference.Get, func(e *editor) {
				if e == nil {
					action("music-2", "选择音乐试听", ghost, d.chooseAudio).Style(s.TextColor(blue)).Tooltip(keyText("选择音乐试听  ·  Ctrl+Shift+O"))
					ui.Spacer()
					return
				}
				tool("music-2", "更换试听文件", d.chooseAudio).Tooltip(keyText("更换试听文件  ·  Ctrl+Shift+O"))
				p.transport(e, true)
			})
		} else {
			p.transport(d.e, true)
		}
		vline(18)
		tool("crosshair", "跳到当前行", d.jumpToRow).Tooltip(keyText("跳到当前行  ·  Ctrl+J"))
		tool("repeat-1", "循环当前行", d.toggleLoop).Tooltip(keyText("循环当前行  ·  Ctrl+L")).Style(s.When(d.loop, s.Background(tint), s.TextColor(blue)))
		ui.Checkbox(d.follow, "跟随播放").OnChange(func() {
			d.a.choices.Follow = d.follow.Peek()
			d.a.savePrefsSoon()
			if d.follow.Peek() {
				d.loop.Set(false)
			}
		})
		action("clock-3", "打轴并前进", primary, func() { d.stamp(false) }).Tooltip(keyText("在当前位置标记当前行或当前字，再移至下一项  ·  Ctrl+T"))
		action("", "标记行尾", button, func() { d.stamp(true) }).Tooltip(keyText("以播放位置作为本行的结束时间  ·  Ctrl+Shift+T"))
	})
}

func (d *lyricDesk) insert() {
	i := d.current.Peek() + 1
	if d.mutate(func(book *lyrics.Sheet) error {
		if len(book.Cues) >= lyrics.MaxLines {
			return fmt.Errorf("歌词行数已达上限")
		}
		book.Cues = slices.Insert(book.Cues, i, lyrics.Cue{Start: -1})
		return nil
	}) {
		d.mode.Set("line")
		d.selectRow(i, false, true)
	}
}
func (d *lyricDesk) join() {
	d.mutate(func(book *lyrics.Sheet) error { return book.Join(d.current.Peek()) })
}
func (d *lyricDesk) remove() {
	i := d.current.Peek()
	d.mutate(func(b *lyrics.Sheet) error {
		if len(b.Cues) == 1 {
			b.Cues[0] = lyrics.Cue{Start: -1}
		} else {
			b.Cues = slices.Delete(b.Cues, i, i+1)
		}
		return nil
	})
}
func (d *lyricDesk) reorder(delta int) {
	i := d.current.Peek()
	j := i + delta
	if j < 0 || j >= len(d.book.Cues) {
		return
	}
	d.mutate(func(b *lyrics.Sheet) error { b.Cues[i], b.Cues[j] = b.Cues[j], b.Cues[i]; return nil })
	d.selectRow(j, false, true)
}
func (d *lyricDesk) sort() {
	d.mutate(func(b *lyrics.Sheet) error {
		slices.SortStableFunc(b.Cues, func(a, b lyrics.Cue) int {
			if a.Start < 0 && b.Start >= 0 {
				return 1
			}
			if b.Start < 0 && a.Start >= 0 {
				return -1
			}
			return int(a.Start - b.Start)
		})
		return nil
	})
}
