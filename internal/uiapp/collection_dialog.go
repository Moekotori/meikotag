package uiapp

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

func (a *App) collectionMenu(m *ui.Menu) {
	off := a.ids.Peek().Len() == 0 || a.querying.Peek() || a.writing.Peek() || a.scanning.Peek()
	for _, name := range []string{healthMode, duplicateMode, transferMode} {
		m.Item(name + "…").Disabled(off).OnClick(func() { a.openCollection(name) })
	}
}
func (a *App) openCollection(mode string) {
	a.showCollection(&collectionView{opts: collectionOptions{mode: mode, selected: a.multi.Peek() && ui.Untrack(a.numChecked) > 0}, fields: organize.TransferOptions{Text: true, Personal: true, Lyrics: true, Cover: true}})
}
func (a *App) showCollection(v *collectionView) {
	a.organizer.Set(&organizer{mode: v.opts.mode, collection: v})
}
func (a *App) collectionDialog(v *collectionView, panel ui.Element) {
	close := func() { a.organizer.Set(nil) }
	if v.report != nil {
		a.collectionResults(v, panel, close)
		return
	}
	panel.Style(s.Width(640), s.MaxWidth(s.Percent(93)), s.MaxHeight(s.Percent(91)), s.Padding(23), s.Gap(16), s.Radius(14), enter)
	opt := v.opts
	dialogTitle("list-filter", opt.mode, close)
	n := ui.Untrack(a.numChecked)
	selected := ui.NewSignal(opt.selected && n > 0)
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		for i, name := range []string{"当前列表  " + count(a.ids.Peek().Len()), "已勾选  " + count(n)} {
			action("", name, ghost, func() { selected.Set(i == 1) }).Disabled(i == 1 && n == 0).Style(s.When(func() bool { return selected.Get() == (i == 1) }, s.Background(tint), s.TextColor(blue)))
		}
	})
	deep, root, target := ui.NewSignal(opt.deep), ui.NewSignal(opt.root), ui.NewSignal(opt.target)
	ui.Column().Style(s.Background(mist), s.Radius(9), s.Padding(16), s.Gap(12)).Children(func() {
		switch opt.mode {
		case healthMode:
			ui.Text("检查标签缺失、乱码、专辑分组、轨号、碟号和录音标识。").Style(label, s.MaxLines(2))
			ui.Checkbox(deep, "深入检查封面清晰度、专辑封面一致性和歌词时间")
			ui.Text("建议选择完整专辑。仅检查已保存的内嵌内容，部分选区可能显示疑似缺轨。").Style(caption, s.MaxLines(3))
		case duplicateMode:
			ui.Text("根据曲名、艺人、时长与录音标识找出相似歌曲，区分不同发行与版本。").Style(label, s.MaxLines(3))
			ui.Checkbox(deep, "逐文件校验内容（会完整读取每首音频）")
			ui.Text("关闭时只比对标签信息。开启后另查相同文件，部分格式还可比对音频区。不会删除、移动或转码。").Style(caption, s.MaxLines(3))
		case transferMode:
			ui.Text("从旧音乐带回标签、封面和歌词。新音源需已加入曲库。").Style(label, s.MaxLines(2))
			for _, item := range []struct {
				name, hint string
				path       *ui.Signal[string]
			}{{"选择旧目录", "只读来源，包含子目录", root}, {"限定新目录", "可选，默认使用上方范围", target}} {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					action("folder-plus", item.name, button, func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: item.name, Directory: true, DefaultPath: item.path.Peek()})
						if err != nil {
							a.notice(err)
						} else if len(paths) > 0 {
							item.path.Set(paths[0])
						}
					})
					ui.Text(func() string { return first(item.path.Get(), item.hint) }).Style(caption, grow).Tooltip(item.path.Get)
					ui.Show(func() bool { return item.path.Get() != "" }, func() { tool("x", "清除"+item.name, func() { item.path.Set("") }) })
				})
			}
			ui.Text("旧目录内的歌曲会从目标中排除。按录音和版本配对，不要求顺序或文件名一致。").Style(caption, s.MaxLines(3))
		}
	})
	ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
		ui.Text("按磁盘内容分析，不包含草稿。可在状态栏停止。").Style(caption, grow, s.MaxLines(2))
		action("", "取消", button, close)
		action("search", "开始分析", primary, func() {
			opt.selected, opt.deep, opt.root, opt.target = selected.Peek(), deep.Peek(), root.Peek(), target.Peek()
			if opt.mode == transferMode && target.Peek() != "" && within(opt.root, opt.target) {
				a.c.Toast("新目录不能位于旧目录内")
				return
			}
			v.opts = opt
			a.runCollection(v)
		}).Disabled(func() bool { return opt.mode == transferMode && root.Get() == "" })
	})
}

func transferChecks(o *organize.TransferOptions) {
	ui.Row().Style(s.Gap(12), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		for _, item := range []struct {
			label, tip string
			field      *bool
		}{
			{"常用标签", "曲名、艺人、专辑、曲序、年份和署名等", &o.Text},
			{"个人标签", "流派、评分、备注和自定义文本，跳过常见音频测量值与录音标识", &o.Personal},
			{"主封面", "只复制主封面", &o.Cover},
			{"内嵌歌词", "含翻译、罗马音等分轨", &o.Lyrics},
			{"同名歌词", "将旧文件旁的歌词嵌入目标，来源冲突时跳过", &o.Sidecars},
			{"允许覆盖", "默认只填空，草稿中的字段始终保留", &o.Overwrite},
		} {
			b := ui.NewSignal(*item.field)
			ui.Checkbox(b, item.label).Tooltip(item.tip).OnChange(func() { *item.field = b.Peek() })
		}
	})
}

func (a *App) collectionResults(v *collectionView, panel ui.Element, close func()) {
	r, mode := v.report, v.opts.mode
	panel.Style(s.Width(1040), s.Height(686), s.MaxWidth(s.Percent(95)), s.MaxHeight(s.Percent(92)), s.Padding(21), s.Gap(13), s.Radius(14), enter)
	dialogTitle("list-filter", mode, close)
	summary := fmt.Sprintf("已检查 %s 首   ·   %s 项结果", count(r.targets), count(len(r.findings)))
	if mode == transferMode {
		summary = fmt.Sprintf("新文件 %s 首   ·   旧文件 %s 首   ·   可靠配对 %s 首", count(r.targets), count(len(r.songs)-r.targets), count(len(r.rows[organize.Reliable])))
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Text(summary).Style(subhead, grow)
		if r.skipped > 0 {
			ui.Text(count(r.skipped)+" 项未核对").Style(caption, s.TextColor(amber)).Tooltip(r.firstError)
		}
		action("arrow-left", "调整范围", ghost, func() { v.report = nil; a.showCollection(v) }).Style(smallStyle)
	})
	if len(r.groups) == 0 {
		ui.Column().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
			icon("check-check", 32).Style(s.TextColor(green))
			ui.Text("已核对的文件中未发现问题").Style(subhead)
			if !v.opts.deep {
				ui.Text("可返回调整范围，开启深入检查。").Style(caption)
			}
			action("", "完成", primary, close)
		})
		return
	}
	group := ui.NewSignal(v.group)
	ui.Row().Style(grow, border, s.Radius(9), s.Overflow(s.Clip), s.Align(s.Stretch)).Children(func() {
		ui.ScrollView().Style(s.Width(164), s.Background(mist), s.Padding(7), s.Gap(3), s.NoShrink(true)).Children(func() {
			for i, name := range r.groups {
				ui.Button("").Label(name).Style(ghost, s.Height(37), s.NoShrink(true), s.Padding(0, 9), s.When(func() bool { return group.Get() == i }, s.Background(tint))).OnClick(func() {
					if i != group.Peek() {
						v.group, v.focus = i, 0
						group.Set(i)
					}
				}).Children(func() {
					ui.Text(name).Style(label, grow, s.When(func() bool { return group.Get() == i }, s.TextColor(blue)))
					ui.Text(count(len(r.rows[name]))).Style(caption)
				})
			}
		})
		ui.DynamicOn(group.Get, func(g int) {
			rows := r.rows[r.groups[g]]
			focus := ui.NewSignal(v.focus)
			ui.Column().Style(s.Width(s.Percent(35)), s.BorderWidth(0, 1, 0, 1), s.BorderColor(line)).Children(func() {
				list := ui.List(rows, func(i int) int { return i }, func(i int, row ui.ListRow) {
					item := r.findings[i]
					song := r.songs[item.Members[0]]
					name := song.DisplayTitle()
					if mode == healthMode && len(item.Members) > 1 {
						name = song.Album + "  ·  " + count(len(item.Members)) + " 首"
					}
					ui.Column().Style(s.Height(60), s.Padding(8, 12), s.Gap(4), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
						ui.Text(name).Style(label).Tooltip(song.Path)
						ui.Text(first(song.Artist, "未知艺术家") + "  ·  " + item.Note).Style(caption).Tooltip(item.Note)
					})
				})
				list.RowHeight(60).Select(focus).SelectionColor(tint).Style(grow).Label("分析结果")
			})
			ui.Column().Style(grow, s.Padding(15), s.Gap(12)).Children(func() {
				ui.DynamicOn(focus.Get, func(index int) {
					if index < 0 || index >= len(rows) {
						return
					}
					v.focus = index
					a.collectionDetail(v, r.findings[rows[index]])
				})
			})
		})
	})
	if mode != healthMode {
		transferChecks(&v.fields)
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		hint := "只读报告  ·  预览后可逐字段取舍"
		if mode == healthMode {
			hint = "点击曲目定位，或选中整组后批量修复"
		}
		ui.Text(hint).Style(caption, grow, s.MaxLines(2))
		action("", "完成", button, close)
		action("list-filter", "选中本组歌曲", button, func() { a.collectionScope(v, r.rows[r.groups[group.Peek()]]) }).Tooltip("在曲库中选中当前分类的所有目标歌曲，用批量规则或补全继续处理")
		if mode == transferMode {
			action("list-music", "迁移歌单", button, func() { a.upgradePlaylist(v) }).Disabled(len(r.rows[organize.Reliable]) == 0).Tooltip("用全部可靠配对替换歌单中的旧路径，另存到原目录")
			action("check-check", "预览可靠配对", primary, func() { a.previewTransfers(v, r.rows[organize.Reliable], false) }).Disabled(len(r.rows[organize.Reliable]) == 0)
		}
	})
}
