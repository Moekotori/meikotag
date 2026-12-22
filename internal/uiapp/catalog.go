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
func (a *App) remove(ids []int64) {
	if len(ids) == 0 || a.scanning.Peek() || a.writing.Peek() {
		return
	}
	for _, id := range ids {
		if a.dirty.PeekHas(id) {
			a.c.Toast("所选文件包含未保存的修改，请先保存或撤销")
			return
		}
	}
	a.ask("从曲库移除 "+count(len(ids))+" 首？", "音乐和同目录的歌词文件都会留在磁盘上。", "移除", func() {
		a.player.reset()
		a.writing.Set(true)
		a.status.Set("正在更新曲库…")
		ctx, cancel := context.WithCancel(a.ctx)
		a.jobCancel = cancel
		go func() {
			defer cancel()
			e := a.db.Remove(ctx, ids)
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
	})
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
		ui.Row().Style(s.Height(84), s.NoShrink(true), s.Padding(0, 21, 0, 26), s.Gap(7), s.When(func() bool { return a.c.Size().Get().Height < 800 }, s.Height(65))).Children(func() {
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
				}).Style(title, s.FontSize(30), s.LetterSpacing(-.4), s.NoShrink(true), s.When(func() bool { return a.c.Size().Get().Width < 1260 }, s.FontSize(24)))
				ui.Text(func() string { return count(a.ids.Get().Len()) + " 首" }).Style(caption, s.FontSize(14), s.Padding(8, 0, 0, 2), s.NoShrink(true))
				ui.Show(func() bool { return a.snapshots.Get() && a.c.Size().Get().Width >= 1350 && a.filter.Get() != "dirty" }, func() {
					action("", "核对标签", ghost, func() { a.checkIndex(a.ids.Peek().All()) }).Style(smallStyle, s.TextColor(blue), s.Padding(0, 6)).Tooltip("≈ 表示统计包含未核对的 ECHO 记录。读取当前列表的实际文件来校正。")
				})
				ui.Spacer()
				ui.Show(a.querying, func() { ui.Spinner().Style(s.Width(15), s.Height(15)) })
				ui.Row().Style(s.Width(s.Percent(43)), s.MaxWidth(430), s.MinWidth(166), s.Height(36), s.Padding(0, 10), s.Gap(8), s.Radius(7), border).Children(func() {
					icon("search", 16).Style(s.TextColor(muted))
					ui.TextInput(a.search).Placeholder("搜索曲目、艺术家、专辑").Label("搜索曲库").Style(grow, s.BorderWidth(0), s.Background(s.Transparent), s.Padding(0), s.Height(33), s.FontSize(14), s.Focused(s.BorderWidth(0), s.Background(s.Transparent))).Ref(&a.searchField)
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
					m.Item("上次批量处理结果").Disabled(a.writing.Peek()).OnClick(a.reopenReport)
					m.Item("重新读取当前文件").OnClick(a.reload)
					m.Item("核对当前列表的文件标签…").Subtitle("按文件更新歌词、封面和标签统计").OnClick(func() { a.checkIndex(a.ids.Peek().All()) })
					m.Item("重新扫描当前目录").OnClick(func() {
						if e := a.current.Peek(); e != nil {
							a.importPaths([]string{filepath.Dir(e.record.Path)})
						}
					})
					m.Item("在文件夹中显示").OnClick(a.reveal)
					m.Separator()
					m.Item("从曲库移除当前歌曲").Danger().OnClick(func() { a.remove(a.selectedIDs()) })
				})
			}, func() {
				ui.Button("").Style(ghost, s.Gap(10), s.Height(34), s.Padding(0, 0, 0, 2)).Label("全选").OnClick(a.toggleAll).Children(func() {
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
				tool("refresh-cw", "核对所选文件的标签", func() { a.checkIndex(a.selectedIDs()) }).Disabled(none)
				tool("table-2", "ECHO 标签表", nil).Menu(a.tableMenu).Disabled(none)
				tool("trash-2", "从曲库移除", func() { a.remove(a.selectedIDs()) }).Disabled(none)
				tool("x", "取消选择", a.clearChecks)
			})
		})
		ui.Box().Style(grow, s.Padding(0, 15, 0, 15)).Children(func() {
			a.list = a.trackList().
				RowHeight(78).Overscan(3).Select(a.active).
				SelectionColor(pair("#f3f3fb", "#24242d")).RowStyle(s.Of(s.Radius(5), s.Hover(s.Background(soft)))).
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
				ui.Box().Style(s.Width(60), s.Height(60), s.Margin(9, 12), s.Radius(2), s.Background(soft))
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
func (a *App) song(t media.Summary, row ui.ListRow) {
	id := t.ID
	selected := func() bool { return a.selectAll.Get() != a.checked.Has(id) }
	ui.Row().Style(s.Height(78), s.Width(s.Fill), s.Padding(0, 16, 0, 12), s.Gap(14)).Children(func() {
		ui.Show(a.choosing, func() {
			ui.Button("").Label("勾选 "+t.DisplayTitle()).Style(ghost, s.Padding(0), s.Height(31), s.Width(18)).OnClick(func() { a.toggleRow(id, ui.Untrack(row.Index)) }).Children(func() {
				ui.DynamicOn(selected, func(on bool) {
					if on {
						icon("square-check", 17).Style(s.TextColor(blue))
					} else {
						icon("square", 17).Style(s.TextColor(muted))
					}
				})
			})
		})
		a.thumbs.thumbnail(t, 60)
		ui.Column().Style(grow, s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(7)).Children(func() {
				ui.Text(t.DisplayTitle()).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.SingleLine(true), s.TextColor(ink), s.When(row.Selected, s.TextColor(blue))).Tooltip(t.Path)
				ui.Show(func() bool { return a.dirty.Has(id) }, func() { dot(amber, 6) })
			})
			desc := byline(t.Artist, t.Album)
			ui.Text(desc).Style(label, s.FontSize(13.5), s.TextColor(body)).Tooltip(desc)
			ui.Row().Style(s.Gap(5), s.Height(17)).Children(func() {
				chip := func(text string) {
					ui.Text(text).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(body), s.Background(pair("#f2f2f5", "#26262b")), s.Radius(4), s.Padding(1, 6), s.SingleLine(true))
				}
				chip(t.Format)
				if q := quality(t); q != "" {
					chip(q)
				}
				if t.Kbps > 0 {
					chip(fmt.Sprintf("%d kbps", t.Kbps))
				}
			})
		})
		tip := "添加歌词"
		col := muted.Alpha(.38)
		if t.HasLyrics {
			tip = "编辑歌词"
			col = blue
		}
		if t.Modified < 0 {
			tip = "ECHO 歌词状态，打开后核对文件"
		}
		tool("captions", tip, func() { a.active.Set(id); a.tab.Set("lyrics") }).Style(s.TextColor(col), s.NoShrink(true))
		d := timeCode(t.Millis)
		if t.Millis <= 0 {
			d = "—"
		}
		ui.Text(d).Style(label, s.FontSize(14), s.Width(55), s.TextAlign(s.End), s.NoShrink(true))
	}).Label(fmt.Sprintf("%s · %s", t.DisplayTitle(), t.Artist))
}
