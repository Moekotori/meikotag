package uiapp

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func (a *App) clearChecks() {
	a.multi.Set(false)
	a.selectAll.Set(false)
	a.checked.Clear()
	a.selectedAnchor = -1
}
func (a *App) numChecked() int {
	if a.selectAll.Get() {
		return max(0, a.ids.Get().Len()-a.checked.Len())
	}
	return a.checked.Len()
}
func (a *App) toggleAll() {
	n := a.ids.Peek().Len()
	if n == 0 || a.querying.Peek() {
		return
	}
	next := ui.Untrack(a.numChecked) != n
	a.clearChecks()
	a.multi.Set(true)
	a.selectAll.Set(next)
}
func (a *App) selectedIDs() []int64 {
	selection := a.selectedSet()
	return slices.AppendSeq(make([]int64, 0, selection.n), selection.ids)
}
func (a *App) toggleRow(id int64, i int) {
	a.checkTrack(id, i, a.c.Modifiers())
}

func (a *App) checkTrack(id int64, i int, mods ui.Modifiers) {
	if a.querying.Peek() {
		return
	}
	ids := a.ids.Peek()
	if i < 0 || i >= ids.Len() || ids.At(i) != id {
		i = ids.Index(id)
	}
	if i < 0 {
		return
	}
	if !ui.Untrack(a.choosing) && mods&ui.Cmd != 0 && mods&ui.Shift == 0 {
		if prev := a.active.Peek(); prev != 0 && prev != id && ids.Index(prev) >= 0 {
			a.checked.Toggle(prev)
		}
	}
	a.multi.Set(true)
	if mods&ui.Shift != 0 && a.selectedAnchor < 0 {
		a.selectedAnchor = ids.Index(a.active.Peek())
	}
	if mods&ui.Shift != 0 && a.selectedAnchor >= 0 && a.selectedAnchor < ids.Len() {
		lo, hi := min(i, a.selectedAnchor), max(i, a.selectedAnchor)
		if hi-lo+1 == ids.Len() {
			a.checked.Clear()
			a.selectAll.Set(true)
		} else {
			a.checked.setInterval(ids, lo, hi+1, !a.selectAll.Peek())
		}
		return
	}
	a.checked.Toggle(id)
	a.selectedAnchor = i
}
func (a *App) reveal() {
	if e := a.current.Peek(); e != nil {
		mygo.Shell.ShowItemInFolder(e.record.Path)
	}
}
func (a *App) remove(ids []int64) { a.removeSet(sliceSet(ids)) }
func (a *App) removeSet(set trackSet) {
	if set.n == 0 || !a.canWrite() {
		return
	}
	dirty := make(map[int64]bool, len(a.drafts))
	for id := range a.drafts {
		dirty[id] = true
	}
	generation := a.draftSeq
	go func() {
		if len(dirty) > 0 {
			for id := range set.ids {
				if dirty[id] {
					a.c.Post(func() { a.c.Toast("所选文件包含未保存的修改，请先保存或撤销") })
					return
				}
			}
		}
		linked, backups, err := a.db.RemovalImpact(a.ctx, set.ids)
		a.c.Post(func() {
			if err != nil {
				a.notice(err)
				return
			}
			if !a.canWrite() {
				return
			}
			detail := "仅移除本地索引。磁盘里的音乐、歌词、备份都会保留。"
			if linked+backups > 0 {
				detail += fmt.Sprintf("\n涉及 %d 首 ECHO 关联和 %d 份备份，ECHO 原库保持不变。", linked, backups)
			}
			a.ask("从曲库移除 "+count(set.n)+" 首？", detail, "移除", func() {
				if !a.canWrite() {
					return
				}
				if generation != a.draftSeq {
					a.c.Toast("草稿已变更，请重新确认")
					return
				}
				a.removeConfirmed(set)
			})
		})
	}()
}
func (a *App) removeConfirmed(set trackSet) {
	a.player.reset()
	a.writing.Set(true)
	a.status.Set("正在更新曲库…")
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	go func() {
		defer cancel()
		removed := selection{blocks: make(map[int64]*selectionBlock)}
		e := a.db.RemoveSet(ctx, func(yield func(int64) bool) {
			for id := range set.ids {
				if !yield(id) {
					return
				}
				removed.recordID(id)
			}
		})
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			a.clearChecks()
			if e != nil {
				a.notice(e)
			} else {
				a.pruneSaved(&removed)
				a.refresh(0, false)
				a.c.Toast("已从曲库移除，文件仍在原处")
			}
		})
	}()
}
func (a *App) sortBy(k string) {
	if a.sort.Peek() == k {
		a.desc.Set(!a.desc.Peek())
	} else {
		a.sort.Set(k)
		a.desc.Set(false)
	}
}
func (a *App) choosing() bool { return a.multi.Get() || a.numChecked() > 0 }
func (a *App) sorting(m *ui.Menu) {
	m.Item("自定义列…").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { a.openSheet(columnsMode) })
	m.Item("碟号与音轨号").Radio(a.sort.Peek() == "field/TRACKNUMBER").OnClick(func() { a.sortBy("field/TRACKNUMBER") })
	m.Item("文件名（自然顺序）").Radio(a.sort.Peek() == "field/@FILE").OnClick(func() { a.sortBy("field/@FILE") })
	m.Separator()
	for _, item := range [][2]string{{"", "添加顺序"}, {"title", "曲名"}, {"artist", "艺术家"}, {"album", "专辑"}, {"format", "格式"}, {"duration", "时长"}} {
		m.Item(item[1]).Radio(a.sort.Peek() == item[0]).OnClick(func() { a.sort.Set(item[0]) })
	}
	m.Separator()
	m.Item("降序").Checked(a.desc.Peek()).OnClick(func() { a.desc.Set(!a.desc.Peek()) })
}
func (a *App) filterTitle() string {
	f := a.filter.Get()
	if f == "echo" {
		return "上次导入"
	}
	for _, item := range navs {
		if item.id == f {
			return item.text
		}
	}
	return "全部曲目"
}

func (a *App) catalogSearch() {
	ui.Row().Style(searchSurface, s.Width(s.Percent(43)), s.MaxWidth(366), s.MinWidth(132)).Children(func() {
		ui.Show(a.querying, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) }, func() { icon("search", 16).Style(s.TextColor(muted)) })
		a.searchField = ui.TextInput(a.search).Placeholder("搜索曲目、艺术家或专辑").OnSubmit(a.openResults)
		a.searchField.Label("搜索曲库").Style(searchInput).
			OnShortcut(0, ui.KeyDown, a.openResults).
			OnShortcut(0, ui.KeyEscape, func() {
				if a.search.Peek() != "" {
					a.search.Set("")
					return
				}
				if ui.Untrack(a.choosing) {
					a.clearChecks()
				}
				a.openResults()
			})
		ui.Show(func() bool { return a.search.Get() != "" }, func() {
			tool("x", "清空搜索", func() { a.search.Set(""); a.searchField.Focus() }).KeepFocus().Style(s.Width(22), s.Height(26))
		}, func() {
			ui.Show(func() bool { return a.c.Size().Get().Width >= 1430 }, func() { ui.Text(keyText("Ctrl+F")).Style(caption, s.FontSize(11.5), s.NoShrink(true)) })
		})
	})
}

func (a *App) openResults() {
	if a.querying.Peek() {
		a.focusResults = true
		return
	}
	a.focusResults = false
	if a.list == nil || !a.list.Valid() || a.ids.Peek().Len() == 0 {
		return
	}
	a.list.Focus()
	a.showTrack(a.active.Peek(), false)
}

func (a *App) catalogTools() {
	ui.Row().Style(s.Height(65), s.NoShrink(true), s.Padding(0, 14, 0, 22), s.Gap(4),
		s.When(func() bool { return a.c.Size().Get().Height < 760 }, s.Height(55)),
		s.When(a.tightList, s.Padding(0, 9, 0, 16), s.Gap(2))).Children(func() {
		ui.Text(a.filterTitle).Style(title, s.FontSize(23), s.LetterSpacing(-.45), s.NoShrink(true), s.When(func() bool { return a.c.Size().Get().Width < 1260 }, s.FontSize(19)))
		ui.Text(func() string { return count(a.ids.Get().Len()) + " 首" }).Style(caption, figures, s.Padding(4, 0, 0, 4))
		ui.Show(func() bool { return a.snapshots.Get() && a.c.Size().Get().Width >= 1490 && a.filter.Get() != "dirty" }, func() {
			action("", "核对标签", ghost, func() { a.checkIndex(a.currentSet()) }).Style(smallStyle, s.TextColor(blue), s.Padding(0, 6)).Tooltip("≈ 包含未核对的曲库记录。读取文件以更新统计。")
		})
		ui.Spacer()
		a.catalogSearch()
		ui.Show(func() bool { return a.advanced() || a.work.scope.Get() != nil }, func() {
			tool("list-filter", modeLabel(filtersMode), func() { a.openSheet(filtersMode) }).Tooltip(keyText("组合筛选  ·  Ctrl+Shift+F")).Style(s.When(func() bool { return a.work.scope.Get() != nil }, s.Background(tint), s.TextColor(blue)))
		})
		tool("list-checks", "多选曲目", func() {
			if ui.Untrack(a.choosing) {
				a.clearChecks()
			} else {
				a.multi.Set(true)
			}
		}).
			Style(s.When(a.choosing, s.TextColor(blue), s.Background(tint))).Disabled(func() bool { return a.ids.Get().Len() == 0 || a.querying.Get() }).Tooltip(keyText("多选曲目  ·  Ctrl 或 Shift + 点击"))
		tool("arrow-up-down", "排序", nil).Menu(a.sorting).Style(s.When(func() bool { return a.sort.Get() != "" || a.desc.Get() }, s.TextColor(blue)))
		tool("ellipsis", "曲库操作", nil).Menu(func(m *ui.Menu) {
			m.Item(modeLabel(columnsMode)+"…").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { a.openSheet(columnsMode) })
			m.Item(modeLabel(filtersMode)+"…").Shortcut(ui.Cmd|ui.Shift, ui.KeyF).OnClick(func() { a.openSheet(filtersMode) })
			m.Separator()
			a.collectionMenu(m)
			m.Separator()
			m.Item("添加文件").Shortcut(ui.Cmd, ui.KeyO).OnClick(func() { a.pick(false) })
			m.Item("添加文件夹").Shortcut(ui.Cmd|ui.Shift, ui.KeyO).OnClick(func() { a.pick(true) })
			m.Separator()
			m.Item("全选当前结果").Shortcut(ui.Cmd, ui.KeyA).Disabled(a.ids.Peek().Len() == 0 || a.querying.Peek()).OnClick(a.toggleAll)
			if !a.hideEcho.Peek() {
				m.Submenu("ECHO 标签表", a.tableMenu)
				m.Item("关联或分析 ECHO 曲目…").Subtitle("按完整路径关联，补全 BPM 和响度").OnClick(a.analyzeSelected)
			}
			m.Submenu("整理与导出", a.organizeMenu)
			if a.recoveryReady.Peek() {
				m.Item("恢复歌词工作台").OnClick(a.restoreWorkbench)
			}
			m.Item("上次批量处理结果").Disabled(a.writing.Peek()).OnClick(a.reopenReport)
			if a.repairCount > 0 {
				m.Item("修复待更新索引").Disabled(a.writing.Peek()).OnClick(a.repairIndexes)
			}
			m.Item("重新读取当前文件").Shortcut(0, ui.KeyF5).OnClick(a.reload)
			m.Item("核对当前列表的文件标签…").Subtitle("按文件更新歌词、封面和标签统计").OnClick(func() { a.checkIndex(a.currentSet()) })
			m.Item("重新扫描当前目录").OnClick(func() {
				if e := a.current.Peek(); e != nil {
					a.importPaths([]string{filepath.Dir(e.record.Path)})
				}
			})
			m.Item("在文件夹中显示").Shortcut(ui.Cmd|ui.Shift, ui.KeyE).OnClick(a.reveal)
			m.Separator()
			m.Item("从曲库移除当前歌曲").Danger().Disabled(a.active.Peek() == 0).OnClick(func() { a.remove([]int64{a.active.Peek()}) })
		})
	})
}

func (a *App) selectionTools() {
	none := func() bool { return a.numChecked() == 0 || a.querying.Get() }
	pending := ui.NewMemo(a.checkedDraftCount).Get
	showSave := func() bool { return a.numChecked() > 0 && a.navCount("save") > 0 }
	tight := func() bool { return showSave() && a.c.Size().Get().Width < 1100 }
	compact := func() bool { return a.c.Size().Get().Width < 1320 || showSave() && a.c.Size().Get().Width < 1540 }
	ui.Row().Style(s.Height(36), s.NoShrink(true), s.Margin(0, 0, 4, 0), s.Padding(0, 4, 0, 11), a.wallFill(wallPanel, soft), s.Radius(5), s.Gap(4), appear).Children(func() {
		ui.Button("").Style(ghost, s.Gap(8), s.Height(32), s.Padding(0, 3)).Label("全选").OnClick(a.toggleAll).Children(func() {
			ui.DynamicOn(func() int {
				n := a.numChecked()
				if n == 0 {
					return 0
				}
				if n == a.ids.Get().Len() {
					return 2
				}
				return 1
			}, func(n int) { icon([]string{"square", "square-minus", "square-check"}[n], 17).Style(s.TextColor(blue)) })
			ui.Text(func() string {
				if a.numChecked() == 0 {
					return "全选"
				}
				return "已选 " + count(a.numChecked()) + " 首"
			}).Style(label, figures, s.FontSize(13), s.TextColor(blue), s.FontWeight(s.Medium))
		})
		ui.Spacer()
		ui.Show(showSave, func() {
			ui.Show(func() bool { return pending() > 0 }, func() {
				ui.Button(func() string { return "保存所选 " + count(pending()) + " 首…" }).OnClick(a.saveSelected).
					Style(primary, smallStyle, s.NoShrink(true)).Disabled(func() bool { return none() || a.scanning.Get() || a.writing.Get() }).
					Tooltip("只保存勾选歌曲中有更改的草稿")
			}, func() {
				ui.Text("所选无更改").Style(caption, s.NoShrink(true), s.Padding(0, 6))
			})
		})
		ui.Show(func() bool { return !a.advanced() || compact() }, func() {
			ui.Show(a.advanced, func() {
				action("", "编辑", ghost, a.batchEdit).Label("批量编辑").Tooltip(keyText("批量编辑  ·  Ctrl+B")).Style(smallStyle).Disabled(none)
				action("", "规则", gentle, func() { a.openSheet(actionsMode) }).Label(modeLabel(actionsMode)).Style(smallStyle).Disabled(none)
				action("", "补全", ghost, func() { a.batchMatch(match.All) }).Label("批量补全").Tooltip(keyText("批量补全  ·  Ctrl+Shift+B")).Style(smallStyle).Disabled(none)
				tool("image", modeLabel(artworkMode), func() { a.openSheet(artworkMode) }).Disabled(none).
					Hidden(tight)
			}, func() {
				ui.DynamicOn(tight, func(narrow bool) {
					edit, fill, style := "pen-line", "cloud-download", gentle
					if narrow {
						edit, fill, style = "", "", ghost
					}
					action(edit, "批量编辑", ghost, a.batchEdit).Tooltip(keyText("批量编辑  ·  Ctrl+B")).Style(smallStyle).Disabled(none)
					action(fill, "批量补全", style, func() { a.batchMatch(match.All) }).Tooltip(keyText("批量补全  ·  Ctrl+Shift+B")).Style(smallStyle).Disabled(none)
				})
			})
			tool("ellipsis", "更多批量操作", nil).Menu(func(m *ui.Menu) {
				if a.mode.Peek() == advancedMode && ui.Untrack(tight) {
					m.Item(modeLabel(artworkMode)).OnClick(func() { a.openSheet(artworkMode) })
				}
				m.Submenu("整理与导出", a.organizeMenu)
				m.Item("核对所选文件的标签").OnClick(func() { a.checkIndex(a.selectedSet()) })
				if !a.hideEcho.Peek() {
					m.Submenu("ECHO 标签表", a.tableMenu)
					m.Item("关联或分析 ECHO 曲目").OnClick(a.analyzeSelected)
				}
				m.Separator()
				m.Item("从曲库移除").Danger().OnClick(func() { a.removeSet(a.selectedSet()) })
			}).Disabled(none)
		}, func() {
			action("pen-line", "批量编辑", ghost, a.batchEdit).Tooltip(keyText("批量编辑  ·  Ctrl+B")).Style(smallStyle).Disabled(none)
			action("sliders-horizontal", modeLabel(actionsMode), gentle, func() { a.openSheet(actionsMode) }).Style(smallStyle).Tooltip(keyText("自定义多步操作  ·  Ctrl+H")).Disabled(none)
			action("cloud-download", "批量补全", ghost, func() { a.batchMatch(match.All) }).Tooltip(keyText("批量补全  ·  Ctrl+Shift+B")).Style(smallStyle).Disabled(none)
			tool("image", modeLabel(artworkMode), func() { a.openSheet(artworkMode) }).Disabled(none)
			tool("album", "整理与导出", nil).Menu(a.organizeMenu).Disabled(none)
			tool("refresh-cw", "核对所选文件的标签", func() { a.checkIndex(a.selectedSet()) }).Disabled(none)
			ui.Show(a.echoVisible, func() {
				tool("table-2", "ECHO 标签表", nil).Menu(a.tableMenu).Disabled(none)
				tool("audio-lines", "关联或分析 ECHO 曲目", a.analyzeSelected).Disabled(none)
			})
			tool("trash-2", "从曲库移除", func() { a.removeSet(a.selectedSet()) }).Disabled(none)
		})
		vline(16)
		tool("x", "取消选择", a.clearChecks).Tooltip("退出多选  ·  Esc")
	})
}

func (a *App) emptyResults() {
	ui.Box().Style(grow, s.Gap(12), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Show(a.querying, func() { ui.Text("正在查找…").Style(caption) }, func() {
			ui.Show(func() bool { return strings.TrimSpace(a.search.Get()) != "" }, func() {
				icon("search", 28).Style(s.TextColor(muted))
				ui.Text(func() string {
					if a.work.scope.Get() != nil {
						return "当前筛选范围内没有匹配的曲目"
					}
					return "在「" + a.filterTitle() + "」中没有匹配的曲目"
				}).Style(subhead)
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Show(func() bool { return a.work.scope.Get() != nil || a.filter.Get() != "all" }, func() {
						action("search", "在全部曲目中搜索", gentle, func() { a.selectFilter("all") }).KeepFocus()
					})
					action("x", "清除关键词", button, func() { a.search.Set(""); a.searchField.Focus() })
				})
			}, func() {
				if a.work.scope.Peek() != nil {
					ui.Text("当前筛选范围内没有匹配的曲目").Style(subhead)
					action("x", "清除组合筛选", gentle, a.clearScope)
					return
				}
				icon("check-check", 28).Style(s.TextColor(green))
				ui.Text(func() string {
					switch a.filter.Get() {
					case "dirty":
						return "没有未保存的草稿"
					case "hasLyrics":
						return "还没有曲目包含歌词原文"
					case "hasCover":
						return "还没有曲目包含封面"
					case "lyrics", "cover", "tags", "missingTitle", "missingArtist", "missingAlbum":
						return "没有" + a.filterTitle() + "的曲目"
					default:
						return "当前列表为空"
					}
				}).Style(subhead)
				action("list-music", "查看全部曲目", gentle, func() { a.filter.Set("all") })
			})
		})
	})
}

func (a *App) catalog() {
	ui.Column().Style(grow, a.wallFill(wallPage, paper)).Children(func() {
		a.catalogTools()
		a.scopeBar()
		a.columnBar()
		ui.Column().Style(grow, s.Padding(0, 12), s.When(a.tightList, s.Padding(0, 8))).Children(func() {
			ui.Show(a.choosing, a.selectionTools)
			ui.Show(func() bool { return !a.choosing() || a.work.columns.Get() != nil }, a.trackHeadings)
			a.list = a.trackList().
				RowHeight(trackHeight).Overscan(3).Select(a.active).
				SelectionColor(s.Transparent).RowStyle(s.Of(s.Radius(5), s.Hover(s.Background(ink.Alpha(.06))), wash)).
				OnActivate(a.audition)
			// The indexed list lays out only virtual rows. Keep the empty
			// state in normal flow even across consecutive zero-hit queries.
			empty := func() bool { return a.ids.Get().Len() == 0 }
			a.list.Style(grow).Hidden(empty).Label("曲目列表").OnKey(a.listKeys()).HighlightText(&ui.TextHighlight{Terms: func() []string { return strings.Fields(a.search.Get()) }, Color: matchMark})
			ui.Show(empty, a.emptyResults)
			if id := a.active.Peek(); id != 0 {
				a.c.Post(func() {
					if a.active.Peek() == id {
						a.showTrack(id, false)
					}
				})
			}
		})
	})
}

func (a *App) listKeys() func(ui.KeyEvent) bool {
	// Track the moving edge so reversing direction shrinks the range.
	// One arrow press changes at most two bits, even for a large library.
	var edge int64
	return func(k ui.KeyEvent) bool {
		if a.c.FocusTakesText() || a.querying.Peek() || a.writing.Peek() {
			return false
		}
		id := a.active.Peek()
		if id == 0 {
			return false
		}
		switch {
		case k.Mods == ui.Shift && (k.Key == ui.KeyUp || k.Key == ui.KeyDown):
			ids := a.ids.Peek()
			i := ids.Index(id)
			if i < 0 {
				return true
			}
			next := i + 1
			if k.Key == ui.KeyUp {
				next = i - 1
			}
			if next < 0 || next >= ids.Len() {
				return true
			}
			if edge != id || a.selectedAnchor < 0 {
				a.clearChecks()
				a.multi.Set(true)
				a.selectedAnchor = i
				a.checked.Toggle(id)
			}
			edge = ids.At(next)
			if i < a.selectedAnchor && next > i || i > a.selectedAnchor && next < i {
				a.checked.setRange([]int64{id}, false)
			} else {
				a.checked.setRange([]int64{edge}, true)
			}
			a.active.Set(edge)
			a.showTrack(edge, false)
			return true
		case k.Mods == checkModifiers() && k.Key == ui.KeySpace:
			if !k.Repeat {
				a.checkTrack(id, -1, 0)
			}
		case k.Mods == 0 && k.Key == ui.KeyF2:
			a.showTrack(id, false)
			a.cell.Set(cellTarget{id, "TITLE"})
		case k.Mods == 0 && (k.Key == ui.KeyDelete || ui.Cmd == ui.Super && k.Key == ui.KeyBackspace):
			if !k.Repeat {
				a.removeSet(a.selectedSet())
			}
		default:
			return false
		}
		edge = 0
		return true
	}
}

func (a *App) trackRow(id int64, row ui.ListRow) {
	hits := map[string]ui.Element{}
	// The list still owns focus, arrow keys and its active (editing) row.
	// Batch membership is independent and stays compact even on Ctrl+A.
	row.Element().OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 && ev.Mods == 0 && !a.writing.Peek() {
			for k, el := range hits {
				if el.Valid() && el.Bounds().Contains(ev.Window) {
					a.cell.Set(cellTarget{id, k})
					break
				}
			}
		}
		if ev.Kind != ui.PointerPress || ev.Button != 0 || ev.Clicks > 1 {
			return
		}
		if ev.Mods&(ui.Cmd|ui.Shift) != 0 || ui.Untrack(a.choosing) {
			a.checkTrack(id, ui.Untrack(row.Index), ev.Mods)
		}
	})
	row.Element().ContextMenu(func(m *ui.Menu) {
		m.Item("勾选此曲").Checked(a.selectAll.Peek() != a.checked.PeekHas(id)).OnClick(func() { a.toggleRow(id, ui.Untrack(row.Index)) })
		m.Item("编辑标签").OnClick(func() { a.active.Set(id); a.tab.Set("tags") })
		m.Submenu("从此列粘贴表格", func(sub *ui.Menu) {
			for _, k := range a.editableColumns() {
				sub.Item(displayField(k)).OnClick(func() { a.pasteCells(cellTarget{id, k}) })
			}
		})
		m.Item("编辑歌词").OnClick(func() { a.editSongLyrics(id) })
		m.Item("在文件夹中显示").OnClick(func() {
			go func() {
				if t, e := a.db.Track(id); e == nil {
					mygo.Shell.ShowItemInFolder(t.Path)
				}
			}()
		})
		m.Separator()
		m.Item("从曲库移除").Danger().OnClick(func() { a.remove([]int64{id}) })
	})
	ui.DynamicOn(a.epoch.Get, func(_ int) {
		p := a.pageFor(id, ui.Untrack(row.Index))
		if p == nil {
			return
		}
		// A probe or save can replace just one summary on this page. Keep
		// the other rows (including their focus and thumbnail jobs) mounted.
		ui.DynamicOn(func() media.Summary { return p.data.Get()[id] }, func(t media.Summary) {
			if t.ID != id {
				ui.Box().Style(s.Width(trackCover), s.Height(trackCover), s.Margin(9, 10), s.Radius(4), s.Background(soft))
				return
			}
			peer := p.peers[id]
			ui.DynamicOn(a.columnSlice, func(p columnPart) {
				clear(hits)
				a.song(t, row, hits, p, peer)
			})
		})
	})
}
func quality(t media.Summary) string {
	parts := []string{}
	if t.Bits > 0 {
		parts = append(parts, fmt.Sprintf("%d bit", t.Bits))
	}
	if t.Rate > 0 {
		parts = append(parts, fmt.Sprintf("%g kHz", float64(t.Rate)/1000))
	}
	return strings.Join(parts, " / ")
}
