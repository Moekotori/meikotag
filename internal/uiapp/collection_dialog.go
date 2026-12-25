package uiapp

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

func (a *App) collectionMenu(m *ui.Menu) {
	off := a.ids.Peek().Len() == 0 || a.querying.Peek() || a.writing.Peek() || a.scanning.Peek()
	for _, name := range []string{healthMode, duplicateMode, localPrintMode, transferMode} {
		m.Item(name + "…").Disabled(off).OnClick(func() { a.openCollection(name) })
	}
}
func (a *App) openCollection(mode string) {
	opt := collectionOptions{mode: mode, selected: a.multi.Peek() && ui.Untrack(a.numChecked) > 0}
	if mode == localPrintMode {
		opt.seed = a.active.Peek()
		opt.allLibrary = true
		opt.selected = false
	}
	a.showCollection(&collectionView{opts: opt, fields: organize.TransferOptions{Text: true, Personal: true, Lyrics: true, Cover: true}})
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
	tooFew := func() bool {
		return opt.mode == duplicateMode && (selected.Get() && n < 2 || !selected.Get() && a.ids.Get().Len() < 2)
	}
	allLibrary, seed := ui.NewSignal(opt.allLibrary), ui.NewSignal(opt.seed > 0)
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		if opt.mode == localPrintMode {
			action("", "整个曲库", ghost, func() { allLibrary.Set(true); selected.Set(false) }).Style(s.When(allLibrary, s.Background(tint), s.TextColor(blue)))
		}
		for i, name := range []string{"当前列表  " + count(a.ids.Peek().Len()), "已勾选  " + count(n)} {
			action("", name, ghost, func() { allLibrary.Set(false); selected.Set(i == 1) }).Disabled(i == 1 && n == 0).Style(s.When(func() bool { return !allLibrary.Get() && selected.Get() == (i == 1) }, s.Background(tint), s.TextColor(blue)))
		}
	})
	byRelease := ui.NewSignal(opt.byRelease)
	deep, root, target := ui.NewSignal(opt.deep), ui.NewSignal(opt.root), ui.NewSignal(opt.target)
	ui.Column().Style(s.Background(mist), s.Radius(9), s.Padding(16), s.Gap(12)).Children(func() {
		switch opt.mode {
		case healthMode:
			ui.Text("检查标签缺失、乱码、专辑分组、轨号、碟号和录音标识。").Style(label, s.MaxLines(2))
			ui.Checkbox(byRelease, "按发行 ID 跨目录归组，缺少 ID 时仍按目录")
			ui.Checkbox(deep, "深入检查封面清晰度、专辑封面一致性和歌词时间")
			ui.Show(func() bool {
				return selected.Get() || a.filter.Get() != "all" || a.search.Get() != "" || a.work.scope.Get() != nil
			}, func() {
				ui.Text("检查缺轨时请选齐整张专辑，包括第 0 轨。").Style(caption)
			})
		case localPrintMode:
			ui.Text("在本机比对音频指纹，最多分析每首的前 120 秒。").Style(label, s.SingleLine(false), s.MaxLines(2)).
				Tooltip("使用 Chromaprint，指纹缓存在本地曲库")
			name := "当前曲目"
			if e := a.current.Peek(); e != nil {
				name = e.record.DisplayTitle()
			}
			ui.Checkbox(seed, "只找这首歌的相似录音 · "+name).Disabled(a.active.Peek() <= 0)
			ui.Show(func() bool { return !seed.Get() }, func() {
				ui.Text("在所选范围内互相比对，每首列出最相似的录音。").Style(caption)
			})
		case duplicateMode:
			ui.Text("根据曲名、艺人、时长与录音标识找出相似歌曲，区分不同发行与版本。").Style(label, s.MaxLines(3))
			ui.Checkbox(deep, "逐文件校验内容（会完整读取每首音频）")
			ui.Show(deep.Get, func() {
				ui.Text("同时查找相同文件，部分格式还会比对音频内容。").Style(caption)
			})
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
		ui.Show(tooFew, func() {
			ui.Text("查重至少需要两首歌曲").Style(caption)
		}, func() {
			ui.Show(func() bool { return a.dirty.Len() > 0 }, func() {
				ui.Text("仅分析已保存的内容").Style(caption)
			})
		})
		ui.Spacer()
		action("", "取消", button, close)
		dialogAction("search", "开始分析", func() {
			opt.byRelease = byRelease.Peek()
			opt.allLibrary = allLibrary.Peek()
			opt.seed = 0
			if seed.Peek() {
				opt.seed = a.active.Peek()
			}
			opt.selected, opt.deep, opt.root, opt.target = selected.Peek(), deep.Peek(), root.Peek(), target.Peek()
			if opt.mode == transferMode && target.Peek() != "" && within(opt.root, opt.target) {
				a.c.Toast("新目录不能位于旧目录内")
				return
			}
			v.opts = opt
			a.runCollection(v)
		}, func() bool { return tooFew() || opt.mode == transferMode && root.Get() == "" })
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
			{"标签中的歌词", "含翻译、罗马音等分轨", &o.Lyrics},
			{"同名歌词", "导入旧文件旁的歌词，来源冲突时跳过", &o.Sidecars},
			{"允许覆盖", "默认只填空，草稿中的字段始终保留", &o.Overwrite},
		} {
			b := ui.NewSignal(*item.field)
			ui.Checkbox(b, item.label).Tooltip(item.tip).OnChange(func() { *item.field = b.Peek() })
		}
	})
}

func (a *App) collectionSummary(v *collectionView, panel ui.Element, close func()) {
	r, mode := v.report, v.opts.mode
	panel.Style(s.Width(488), s.MaxWidth(s.Percent(94)), s.Padding(23), s.Gap(18), s.Radius(14), enter)
	dialogTitle("list-filter", mode, close)
	line := "已检查 " + count(r.targets) + " 首，未发现问题"
	switch mode {
	case duplicateMode:
		line = "已比对 " + count(r.targets) + " 首，未发现重复歌曲"
		if !v.opts.deep {
			line = "已核对 " + count(r.targets) + " 首的标签，未发现重复"
		}
		if r.targets < 2 {
			line = "可比对的歌曲不足两首"
		}
	case localPrintMode:
		line = fmt.Sprintf("可用指纹 %d 首，未找到相似录音", r.measured)
	case transferMode:
		line = fmt.Sprintf("新文件 %s 首，旧文件 %s 首，未找到配对", count(r.targets), count(len(r.songs)-r.targets))
	}
	ui.Text(line).Style(subhead, s.SingleLine(false))
	if r.skipped > 0 {
		ui.Text(count(r.skipped)+" 项未核对 · "+r.firstError).Style(caption, s.TextColor(amber), s.MaxLines(2)).Tooltip(r.firstError)
	}
	ui.Row().Style(s.Gap(9)).Children(func() {
		action("arrow-left", "调整范围", ghost, func() { v.report = nil; a.showCollection(v) })
		ui.Spacer()
		if !v.opts.deep && (mode == healthMode || mode == duplicateMode && r.targets >= 2) {
			label, hint := "深入检查", "检查封面清晰度、专辑封面一致性和歌词时间"
			if mode == duplicateMode {
				label, hint = "逐文件校验", "完整读取所选音频并比对文件内容"
			}
			action("search", label, gentle, func() {
				next := *v
				next.report = nil
				next.opts.deep = true
				a.runCollection(&next)
			}).Tooltip(hint)
		}
		action("", "完成", primary, close)
	})
}

func (a *App) collectionResults(v *collectionView, panel ui.Element, close func()) {
	r, mode := v.report, v.opts.mode
	if len(r.groups) == 0 {
		a.collectionSummary(v, panel, close)
		return
	}
	panel.Style(s.Width(1040), s.Height(686), s.MaxWidth(s.Percent(95)), s.MaxHeight(s.Percent(92)), s.Padding(21), s.Gap(13), s.Radius(14), enter)
	dialogTitle("list-filter", mode, close)
	summary := fmt.Sprintf("已检查 %s 首   ·   %s 项结果", count(r.targets), count(len(r.findings)))
	if mode == localPrintMode {
		summary = fmt.Sprintf("可用指纹 %d 首 · 缓存命中 %d 首 · %d 对相似录音", r.measured, r.cached, len(r.findings))
	}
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
			focus := ui.NewSignal(rows[min(v.focus, len(rows)-1)])
			ui.Column().Style(s.Width(s.Percent(35)), s.BorderWidth(0, 1, 0, 1), s.BorderColor(line)).Children(func() {
				list := ui.List(rows, func(i int) int { return i }, func(i int, row ui.ListRow) {
					item := r.findings[i]
					member := item.Members[0]
					if mode == localPrintMode {
						member = item.Members[1]
					}
					song := r.songs[member]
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
					pos, found := slices.BinarySearch(rows, index)
					if !found {
						return
					}
					v.focus = pos
					a.collectionDetail(v, r.findings[index])
				})
			})
		})
	})
	if mode != healthMode && mode != localPrintMode {
		transferChecks(&v.fields)
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		hint := "只读报告  ·  预览后可逐字段取舍"
		if mode == localPrintMode {
			hint = "仅供试听比对，指纹相似不能确定母带或发行版本"
		}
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
