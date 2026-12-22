package uiapp

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

func (d *lyricDesk) side() {
	ui.Row().Style(s.Height(47), s.Padding(5, 16, 0, 8), s.Gap(3), s.NoShrink(true), rowline).Children(func() {
		tabs := []scopeChoice{{"line", "逐行"}, {"word", "逐字"}}
		if d.main() {
			tabs = append(tabs, scopeChoice{"voice", "演唱信息"})
		}
		tabs = append(tabs, scopeChoice{"preview", "预览"})
		tabStrip(tabs, d.mode.Get, func(id string) { d.mode.Set(id); clear(d.invalid); d.group = "" }, 73)
		ui.Spacer()
		tool("chevron-up", "上一行", func() { d.selectRow(d.current.Peek()-1, true, true) }).Disabled(func() bool { return d.current.Get() == 0 })
		tool("chevron-down", "下一行", func() { d.selectRow(d.current.Peek()+1, true, true) }).Disabled(func() bool { d.tick.Get(); return d.current.Get()+1 >= len(d.book.Cues) })
	})
	ui.Row().Style(s.NoShrink(true), s.Padding(11, 20, 7, 23), s.Gap(8)).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("第 %d 行", d.current.Get()+1) }).Style(subhead, s.FontSize(17))
		ui.Text(func() string {
			d.tick.Get()
			i := d.current.Get()
			c := d.cue(i)
			if c.Start < 0 {
				return "未打轴"
			}
			return fmt.Sprintf("%.3f 秒", float64(d.book.EndAt(i)-c.Start)/1000)
		}).Style(caption)
		ui.Spacer()
		action("", "−100 ms", ghost, func() { d.moveLine(-100) }).Style(smallStyle, s.Padding(0, 5)).Tooltip("当前行整体提前 100 毫秒")
		action("", "+100 ms", ghost, func() { d.moveLine(100) }).Style(smallStyle, s.Padding(0, 5)).Tooltip("当前行整体推迟 100 毫秒")
	})
	// Switch modes with a single entrance. A word nudge or playback
	// advancing a line should never move the fields under the pointer.
	modes := []string{"line", "word", "voice", "preview"}
	previous := slices.Index(modes, d.mode.Peek())
	ui.DynamicOn(d.mode.Get, func(mode string) {
		next := slices.Index(modes, mode)
		motion := pageMotion(previous, next)
		previous = next
		ui.Column().Style(grow, motion).Children(func() {
			if mode == "preview" {
				ui.DynamicOn(d.tick.Get, func(_ int) {
					lines := make([]lyrics.Line, len(d.book.Cues))
					for i, c := range d.book.Cues {
						text := c.Text
						if c.Translation != "" {
							text += "\n" + c.Translation
						}
						lines[i] = lyrics.Line{Start: c.Start, End: c.End, Text: text}
					}
					ui.Column().Style(grow, s.Padding(8, 16)).Children(func() {
						d.a.previewRows(newLyricPreview(lines))
					})
				})
				return
			}
			ui.DynamicOn(func() [2]int { return [2]int{d.current.Get(), d.redraw.Get()} }, func(v [2]int) {
				switch mode {
				case "word":
					d.words(v[0])
				case "voice":
					d.vocals(v[0])
				default:
					d.lineDetail(v[0])
				}
			})
		})
	})
}

func (d *lyricDesk) lineDetail(i int) {
	ui.ScrollView().Style(grow, s.Padding(6, 22, 18, 22), s.Gap(15)).Children(func() {
		d.times(i, -1)
		c := d.cue(i)
		bodyText := ui.NewSignal(c.Text)
		var area *ui.TextAreaElement
		ui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text("原文").Style(caption)
				ui.Spacer()
				action("scissors", "拆行", ghost, func() {
					if area == nil || !area.Valid() {
						return
					}
					_, pos := area.TextSelection()
					if d.mutate(func(b *lyrics.Sheet) error { return b.Split(i, pos) }) {
						d.selectRow(i+1, false, true)
					}
				}).Style(smallStyle, s.Height(24)).Tooltip("从原文光标处拆开，译文和注释保留在前一行")
				action("combine", "合并下行", ghost, d.join).Style(smallStyle, s.Height(24)).Disabled(i+1 >= len(d.book.Cues))
			})
			area = ui.TextArea(bodyText).Placeholder("输入本行歌词").OnChange(func() { d.setText(i, lyrics.Main, bodyText.Peek()) })
			area.Style(fieldStyle, s.Height(74), s.FontSize(17), s.LineHeight(1.52)).Label("本行原文").OnFocus(d.editFocus)
		})
		if d.main() {
			d.textField(i, lyrics.Trans, "翻译", "输入对应的译文")
			d.textField(i, lyrics.Roman, "罗马音", "输入发音或罗马音")
			d.textField(i, lyrics.Kana, "假名", "输入日文假名")
		}
		ui.Box().Style(rule)
		ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
			action("plus", "插入下一行", ghost, d.insert).Style(smallStyle, s.TextColor(blue))
			ui.Spacer()
			tool("arrow-up", "上移当前行", func() { d.reorder(-1) }).Disabled(i == 0)
			tool("arrow-down", "下移当前行", func() { d.reorder(1) }).Disabled(i+1 >= len(d.book.Cues))
			tool("trash-2", "删除当前行", d.remove).Style(s.TextColor(danger))
		})
	})
}
func (d *lyricDesk) editFocus(on bool) {
	if on {
		d.follow.Set(false)
	}
}
func (d *lyricDesk) setText(i int, key, v string) {
	if i != d.current.Peek() || d.cue(i).Value(key) == v {
		return
	}
	d.remember(i, "cue/"+key)
	d.book.Cues[i].Set(key, v)
	d.mark(false, false)
}
func (d *lyricDesk) textField(i int, key, name, prompt string) {
	value := ui.NewSignal(d.cue(i).Value(key))
	ui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		ui.Text(name).Style(caption)
		if d.book.Blocked(key) && d.book.Mode != lyrics.EchoJSON {
			ui.Text("未与原文对齐，保留原轨。可在导入时按行号对齐。").Style(caption, s.TextColor(amber))
			return
		}
		ui.TextInput(value).Placeholder(prompt).OnChange(func() { d.setText(i, key, value.Peek()) }).Style(fieldStyle, s.Height(38)).Label("本行" + name).OnFocus(d.editFocus)
	})
}
func (d *lyricDesk) vocals(i int) {
	ui.ScrollView().Style(grow, s.Padding(6, 22, 20, 22), s.Gap(15)).Children(func() {
		ui.Text(d.cue(i).Text).Style(subhead, s.FontSize(17))
		d.textField(i, "singer", "演唱者", "例如 主唱")
		d.textField(i, "agent", "演唱者 ID", "例如 v1")
		d.textField(i, "part", "歌曲段落", "例如 verse 或 chorus")
		d.textField(i, "backing", "和声", "第一条和声，保留其他声部")
		ui.Text("演唱信息保存在 ECHO 歌词中。使用分轨时会保留 ECHO 文档。改写和声文字会清除该声部原有的逐字时间。").Style(s.FontSize(13), s.TextColor(muted), s.LineHeight(1.65))
	})
}

func (d *lyricDesk) times(i, j int) {
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		for _, end := range []bool{false, true} {
			label := "开始"
			if end {
				label = "结束"
			}
			if j >= 0 {
				label = "字" + label
			}
			read := func() string {
				c := d.cue(i)
				if j >= len(c.Words) {
					return ""
				}
				start, finish := c.Start, c.End
				if j >= 0 {
					start, finish = c.Words[j].Start, c.Words[j].End
				}
				if end {
					if finish <= 0 {
						return ""
					}
					return lyrics.Time(finish)
				}
				if start < 0 {
					return ""
				}
				return lyrics.Time(start)
			}
			active := false
			value := ui.NewSignal(read())
			problem := ui.NewSignal(false)
			ui.Watch(d.tick.Get, func(_, _ int) {
				if !active && !problem.Peek() {
					value.Set(read())
				}
			})
			ui.Column().Style(grow, s.Gap(6)).Children(func() {
				ui.Text(label + "时间").Style(caption)
				ui.Row().Style(s.Gap(4)).Children(func() {
					hint := "未打轴"
					if end {
						hint = "自动"
					}
					change := func() {
						raw := strings.TrimSpace(value.Peek())
						v, err := lyrics.ReadTime(raw)
						if raw == "" && end {
							v = 0
							err = nil
						}
						if raw == "" && !end && j < 0 && len(d.cue(i).Words) == 0 {
							v = -1
							err = nil
						}
						if err == nil {
							err = d.setTime(i, j, end, v)
						}
						problem.Set(err != nil)
						if err != nil {
							d.invalid[label] = true
						} else {
							delete(d.invalid, label)
						}
					}
					ui.TextInput(value).Placeholder(hint).OnChange(change).OnSubmit(func() {
						if problem.Peek() {
							d.a.c.Toast("请填写分:秒.毫秒，或输入整数毫秒")
						} else {
							value.Set(read())
						}
					}).Style(fieldStyle, grow, s.FontSize(14.5), s.When(problem, s.BorderColor(danger))).Label(label + "时间").Tooltip("分:秒.毫秒，或整数毫秒").OnFocus(func(f bool) {
						active = f
						d.editFocus(f)
						if !f && !problem.Peek() {
							value.Set(read())
						}
					})
					tool("crosshair", "当前位置设为"+label, func() {
						ms := d.a.player.position()
						if e := d.setTime(i, j, end, ms); e != nil {
							d.a.notice(e)
							return
						}
						delete(d.invalid, label)
						problem.Set(false)
						value.Set(read())
					}).Style(s.Width(26), s.Height(30))
				})
			})
		}
	})
}
func (d *lyricDesk) setTime(i, j int, end bool, ms int64) error {
	if d.current.Peek() != i {
		return nil
	}
	c := d.cue(i)
	if j < 0 {
		switch {
		case end:
			if ms > 0 && ms <= c.Start {
				return fmt.Errorf("结束时间需晚于开始时间")
			}
			c.End = ms
		case ms < 0:
			c.Start = -1
			c.End = 0
		case c.Start < 0:
			c.Start = ms
		default:
			var err error
			c, err = c.Shift(ms - c.Start)
			if err != nil {
				return err
			}
		}
	} else if j < len(c.Words) {
		c.Words = slices.Clone(c.Words)
		w := &c.Words[j]
		if end {
			if ms > 0 && ms <= w.Start {
				return fmt.Errorf("结束时间需晚于开始时间")
			}
			w.End = ms
		} else {
			if j > 0 && ms < c.Words[j-1].Start {
				return fmt.Errorf("不能早于上一字")
			}
			if j > 0 && c.Words[j-1].End == w.Start {
				c.Words[j-1].End = ms
			}
			if j == 0 && ms < c.Start {
				c.Start = ms
			}
			w.Start = ms
		}
	} else {
		return nil
	}
	d.remember(i, fmt.Sprintf("time/%d/%t", j, end))
	d.book.Cues[i] = c
	d.mark(true, false)
	return nil
}

func (d *lyricDesk) segment(i int, letters bool) {
	run := func() {
		if d.mutate(func(b *lyrics.Sheet) error {
			if !d.main() && !strings.HasPrefix(b.Key, "SYLT:") && b.Mode == lyrics.Separated {
				b.Mode = "增强 LRC"
			}
			return b.Segment(i, letters, d.a.player.position())
		}) {
			d.selectWord(0, false)
		}
	}
	if len(d.cue(i).Words) > 0 {
		d.a.ask("重新划分这一行？", "将按当前行的起止时间重新分配逐字时间。可以撤销。", "重新划分", run)
	} else {
		run()
	}
}
func (d *lyricDesk) words(i int) {
	c := d.cue(i)
	ui.Column().Style(grow, s.Padding(6, 21, 14, 21), s.Gap(11)).Children(func() {
		ui.Text(func() string { d.tick.Get(); return first(d.cue(i).Text, "请先填写原文") }).Style(subhead, s.FontSize(17)).Tooltip(func() string { d.tick.Get(); return d.cue(i).Text })
		ui.Row().Style(s.Gap(7), s.NoShrink(true)).Children(func() {
			action("", "按字划分", gentle, func() { d.segment(i, true) }).Style(smallStyle)
			action("", "按词划分", ghost, func() { d.segment(i, false) }).Style(smallStyle)
			ui.Spacer()
			if len(c.Words) > 0 {
				action("", "清除逐字", ghost, func() { d.mutate(func(b *lyrics.Sheet) error { b.Cues[i].Words = nil; return nil }) }).Style(smallStyle)
			}
		})
		if len(c.Words) == 0 {
			ui.Box().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(0, 18)).Children(func() {
				icon("audio-lines", 26).Style(s.TextColor(muted))
				ui.Text("从这一行开始打轴").Style(subhead)
				ui.Text("按字或按词划分，播放时按 Ctrl+T 标记每个字的开始。").Style(s.FontSize(13), s.TextColor(muted), s.LineHeight(1.6), s.TextAlign(s.Center))
			})
			return
		}
		ui.DynamicOn(d.word.Get, func(j int) {
			if j < 0 || j >= len(d.cue(i).Words) {
				return
			}
			word := ui.NewSignal(d.cue(i).Words[j].Text)
			var entry *ui.TextInputElement
			ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
				tool("chevron-left", "上一字", func() { d.selectWord(j-1, true) }).Disabled(j == 0)
				entry = ui.TextInput(word).OnChange(func() {
					if i != d.current.Peek() || j != d.word.Peek() {
						return
					}
					d.remember(i, fmt.Sprintf("beat/%d", j))
					cue := &d.book.Cues[i]
					cue.Words = slices.Clone(cue.Words)
					cue.Words[j].Text = word.Peek()
					cue.Text = lyrics.WordText(cue.Words)
					d.mark(false, false)
				})
				entry.Style(fieldStyle, grow).Label("当前字词").OnFocus(d.editFocus)
				tool("chevron-right", "下一字", func() { d.selectWord(j+1, true) }).Disabled(j+1 >= len(c.Words))
				tool("scissors", "从光标处拆开字词", func() {
					_, pos := entry.TextSelection()
					d.mutate(func(b *lyrics.Sheet) error { return b.Cues[i].SplitWord(j, pos) })
				})
				tool("combine", "合并下一字", func() { d.mutate(func(b *lyrics.Sheet) error { return b.Cues[i].JoinWord(j) }) }).Disabled(j+1 >= len(c.Words))
			})
			d.times(i, j)
		})
		ui.Row().Style(rowline, s.Height(26), s.NoShrink(true), s.Padding(0, 9), s.Gap(10)).Children(func() {
			ui.Text("字词").Style(caption, grow)
			ui.Text("开始").Style(caption, figures, s.Width(86))
			ui.Text("结束").Style(caption, figures, s.Width(86))
		})
		ids := make([]int, len(c.Words))
		for j := range ids {
			ids[j] = j
		}
		list := ui.List(ids, func(j int) int { return j }, func(j int, _ ui.ListRow) {
			get := func() lyrics.Beat {
				d.tick.Get()
				v := d.cue(i).Words
				if j >= len(v) {
					return lyrics.Beat{Start: -1}
				}
				return v[j]
			}
			active := func() bool { return d.word.Get() == j }
			sung := func() bool {
				if !d.a.player.playing.Get() {
					return false
				}
				ms := d.a.player.ms.Get()
				d.tick.Get()
				cue := d.cue(i)
				return j < len(cue.Words) && ms >= cue.Words[j].Start && ms < cue.WordEnd(j, d.book.EndAt(i))
			}
			ui.Row().Style(s.Height(36), s.Padding(0, 9), s.Gap(10), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(mist)), s.When(sung, s.Background(soft)), s.When(active, s.Background(tint)), wash).Label(fmt.Sprintf("第%d字", j+1)).OnClick(func() { d.selectWord(j, true) }).Children(func() {
				selectionMark(active, 8)
				ui.Text(func() string { return get().Text }).Style(label, grow, wash, s.When(active, s.TextColor(blue)), s.When(sung, s.TextColor(green), s.FontWeight(s.Bold)))
				ui.Text(func() string { return prettyTime(get().Start) }).Style(caption, figures, s.Width(86))
				ui.Text(func() string {
					v := get()
					if v.End == 0 {
						return "自动"
					}
					return prettyTime(v.End)
				}).Style(caption, figures, s.Width(86))
			})
		}).RowHeight(36)
		list.Style(grow, s.MinHeight(42)).Label("逐字时间")
		ui.Watch(d.word.Get, func(j, _ int) {
			if list.Valid() {
				revealCue(list, j)
			}
		})
	})
}
