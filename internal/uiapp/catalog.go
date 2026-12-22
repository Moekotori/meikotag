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
	next := !a.selectAll.Peek() || a.checked.PeekLen() > 0
	if a.checked.PeekLen() == a.ids.Peek().Len() && !a.selectAll.Peek() {
		next = false
	}
	a.clearChecks()
	a.selectAll.Set(next && a.ids.Peek().Len() != 0)
}
func (a *App) selectedIDs() []int64 {
	if a.selectAll.Peek() {
		if a.checked.PeekLen() == 0 {
			return a.ids.Peek().All()
		}
		return slices.DeleteFunc(a.ids.Peek().All(), a.checked.PeekHas)
	}
	ids := a.checked.PeekKeys()
	if len(ids) == 0 && a.active.Peek() != 0 {
		return []int64{a.active.Peek()}
	}
	return ids
}
func (a *App) toggleRow(id int64, i int) {
	ids := a.ids.Peek()
	if i < 0 || i >= ids.Len() || ids.At(i) != id {
		i = ids.Index(id)
	}
	if i < 0 {
		return
	}
	if a.c.Modifiers()&ui.Shift != 0 && a.selectedAnchor >= 0 && a.selectedAnchor < ids.Len() {
		lo, hi := min(i, a.selectedAnchor), max(i, a.selectedAnchor)
		if hi-lo+1 == ids.Len() {
			a.checked.Clear()
			a.selectAll.Set(true)
		} else {
			a.checked.setInterval(ids, lo, hi+1, !a.selectAll.Peek())
		}
	} else {
		a.checked.Toggle(id)
	}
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
		e := a.db.RemoveSet(ctx, set.ids)
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			a.clearChecks()
			if e != nil {
				a.notice(e)
			} else {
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
	for _, item := range [][2]string{{"", "添加顺序"}, {"title", "曲名"}, {"artist", "艺术家"}, {"album", "专辑"}, {"format", "格式"}, {"duration", "时长"}} {
		m.Item(item[1]).Radio(a.sort.Peek() == item[0]).OnClick(func() { a.sort.Set(item[0]) })
	}
	m.Separator()
	m.Item("降序").Checked(a.desc.Peek()).OnClick(func() { a.desc.Set(!a.desc.Peek()) })
}
func (a *App) catalog() {
	ui.Column().Style(grow, s.Background(paper)).Children(func() {
		ui.Row().Style(s.Height(68), s.NoShrink(true), s.Padding(0, 17, 0, 24), s.Gap(5), s.When(func() bool { return a.c.Size().Get().Height < 760 }, s.Height(56))).Children(func() {
			ui.Show(func() bool { return !a.choosing() }, func() {
				ui.Text(func() string {
					if a.search.Get() != "" {
						return "搜索结果"
					}
					if a.filter.Get() == "echo" {
						return "上次导入"
					}
					for _, v := range navs {
						if a.filter.Get() == v.id {
							return v.text
						}
					}
					return "曲目"
				}).Style(title, s.FontSize(26), s.LetterSpacing(-.5), s.NoShrink(true), s.When(func() bool { return a.c.Size().Get().Width < 1260 }, s.FontSize(22)))
				ui.Text(func() string { return count(a.ids.Get().Len()) + " 首" }).Style(caption, figures, s.FontSize(13), s.Padding(6, 0, 0, 3), s.NoShrink(true))
				ui.Show(func() bool { return a.snapshots.Get() && a.c.Size().Get().Width >= 1350 && a.filter.Get() != "dirty" }, func() {
					action("", "核对标签", ghost, func() { a.checkIndex(a.currentSet()) }).Style(smallStyle, s.TextColor(blue), s.Padding(0, 6)).Tooltip("≈ 表示统计包含未核对的 ECHO 记录。读取当前列表的实际文件来校正。")
				})
				ui.Spacer()
				ui.Show(a.querying, func() { ui.Spinner().Style(s.Width(15), s.Height(15)) })
				ui.Row().Style(searchSurface, s.Width(s.Percent(41)), s.MaxWidth(370), s.MinWidth(134)).Children(func() {
					icon("search", 16).Style(s.TextColor(muted))
					ui.TextInput(a.search).Placeholder("搜索曲目、艺术家或专辑").Label("搜索曲库").Style(grow, s.BorderWidth(0), s.Background(s.Transparent), s.Padding(0), s.Height(31), s.FontSize(13), s.Focused(s.BorderWidth(0), s.Background(s.Transparent))).Ref(&a.searchField)
					ui.Show(func() bool { return a.search.Get() != "" }, func() {
						tool("x", "清空搜索", func() { a.search.Set("") }).Style(s.Width(20), s.Height(23))
					}, func() {
						ui.Show(func() bool { return a.c.Size().Get().Width >= 1420 }, func() { ui.Text("Ctrl F").Style(caption, s.FontSize(12), s.NoShrink(true)) })
					})
				})
				tool("list-checks", "多选曲目", func() { a.multi.Set(true) })
				tool("arrow-up-down", "排序", nil).Menu(a.sorting)
				tool("ellipsis", "曲库操作", nil).Menu(func(m *ui.Menu) {
					m.Item("添加文件").Shortcut(ui.Cmd, ui.KeyO).OnClick(func() { a.pick(false) })
					m.Item("添加文件夹").Shortcut(ui.Cmd|ui.Shift, ui.KeyO).OnClick(func() { a.pick(true) })
					m.Separator()
					m.Item("全选当前结果").OnClick(a.toggleAll)
					m.Submenu("ECHO 标签表", a.tableMenu)
					if a.recoveryReady.Peek() {
						m.Item("恢复歌词工作台").OnClick(a.restoreWorkbench)
					}
					m.Item("上次批量处理结果").Disabled(a.writing.Peek()).OnClick(a.reopenReport)
					m.Item("重新读取当前文件").OnClick(a.reload)
					m.Item("核对当前列表的文件标签…").Subtitle("按文件更新歌词、封面和标签统计").OnClick(func() { a.checkIndex(a.currentSet()) })
					m.Item("重新扫描当前目录").OnClick(func() {
						if e := a.current.Peek(); e != nil {
							a.importPaths([]string{filepath.Dir(e.record.Path)})
						}
					})
					m.Item("在文件夹中显示").OnClick(a.reveal)
					m.Separator()
					m.Item("从曲库移除当前歌曲").Danger().OnClick(func() { a.removeSet(a.selectedSet()) })
				})
			}, func() {
				ui.Button("").Style(ghost, s.Gap(10), s.Height(34), s.Padding(0, 0, 0, 2), feedback).Label("全选").OnClick(a.toggleAll).Children(func() {
					ui.DynamicOn(func() int {
						n := a.numChecked()
						if n == 0 {
							return 0
						}
						if n == a.ids.Get().Len() {
							return 2
						}
						return 1
					}, func(n int) { icon([]string{"square", "square-minus", "square-check"}[n], 17) })
					ui.Text(func() string {
						if a.numChecked() == 0 {
							return "全选"
						}
						return "已选 " + count(a.numChecked()) + " 首"
					}).Style(subhead)
				})
				ui.Spacer()
				none := func() bool { return a.numChecked() == 0 }
				action("sliders-horizontal", "批量编辑", ghost, a.batchEdit).Disabled(none)
				action("cloud-download", "批量补全", ghost, func() { a.batchMatch(match.All) }).Disabled(none)
				tool("refresh-cw", "核对所选文件的标签", func() { a.checkIndex(a.selectedSet()) }).Disabled(none)
				tool("table-2", "ECHO 标签表", nil).Menu(a.tableMenu).Disabled(none)
				tool("trash-2", "从曲库移除", func() { a.removeSet(a.selectedSet()) }).Disabled(none)
				tool("x", "取消选择", a.clearChecks)
			})
		})
		ui.Column().Style(grow, s.Padding(0, 13)).Children(func() {
			a.trackHeadings()
			a.list = a.trackList().
				RowHeight(trackHeight).Overscan(3).Select(a.active).
				SelectionColor(tint).RowStyle(s.Of(s.Radius(7), s.Hover(s.Background(soft)), wash)).
				OnActivate(func(id int64) {
					if e := a.current.Peek(); e != nil && e.record.ID == id {
						a.player.toggle()
					}
				})
			a.list.Style(grow).Label("曲目列表")
			a.list.Children(func() {
				ui.Box().Style(grow, s.Gap(12), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					icon("search", 36).Style(s.TextColor(muted))
					ui.Text(func() string {
						if a.querying.Get() {
							return "搜索中…"
						}
						return "没有符合条件的歌曲"
					}).Style(subhead)
					action("list-restart", "查看全部音乐", gentle, func() { a.search.Set(""); a.filter.Set("all") })
				})
			})
		})
	})
}
func (a *App) trackRow(id int64, row ui.ListRow) {
	row.Element().ContextMenu(func(m *ui.Menu) {
		m.Item("勾选此曲").Checked(a.selectAll.Peek() != a.checked.PeekHas(id)).OnClick(func() { a.toggleRow(id, ui.Untrack(row.Index)) })
		m.Item("编辑标签").OnClick(func() { a.active.Set(id); a.tab.Set("tags") })
		m.Item("编辑歌词").OnClick(func() { a.active.Set(id); a.tab.Set("lyrics") })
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
		ui.Dynamic(func() {
			t, ok := p.data.Get()[id]
			if !ok {
				ui.Box().Style(s.Width(trackCover), s.Height(trackCover), s.Margin(9, 10), s.Radius(4), s.Background(soft))
				return
			}
			a.song(t, row)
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
