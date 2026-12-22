package uiapp

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

func (a *App) tableMenu(m *ui.Menu) {
	m.Item("预览并导入…").Subtitle("可多选，按 ECHO ID 和文件名核对，空单元格保留原值").OnClick(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择一份或多份 ECHO 标签表", Multiple: true, Filters: []mygo.FileFilter{{Name: "ECHO 标签表", Extensions: []string{"tsv", "csv"}}}})
		if err != nil {
			a.notice(err)
			return
		}
		if len(paths) > 0 {
			a.tableFiles(paths, false, false)
		}
	})
	m.Item("导出标签…").Subtitle("每 200 首或 1 MiB 自动分卷").OnClick(func() { a.tableFiles(nil, true, false) })
	m.Item("导出标签和主歌词…").Subtitle("只导出首份主歌词，其他版本保留在文件中").OnClick(func() { a.tableFiles(nil, true, true) })
}
func (a *App) tableFiles(paths []string, export, withLyrics bool) {
	if !a.canWrite() {
		return
	}
	selection := a.selectedSet()
	if selection.n == 0 {
		a.c.Toast("请先选择曲目")
		return
	}
	var path string
	if export {
		name, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出 ECHO 标签表 · 多份将放入新文件夹", DefaultPath: "MeikoTag.tsv", Filters: []mygo.FileFilter{{Name: "ECHO 标签表", Extensions: []string{"tsv"}}}})
		if err != nil || name == "" {
			a.notice(err)
			return
		}
		path = name
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在核对 ECHO 标签表…")
	go func() {
		defer cancel()
		err := a.journal.flush()
		var preview *library.TablePreview
		var n int
		if err == nil && export {
			path, n, err = writeParts(ctx, path, ".tsv", func(emit func([]byte) error) error {
				return a.db.ExportSheets(ctx, selection.ids, withLyrics, emit)
			})
		} else if err == nil {
			preview, err = a.db.PreviewTables(ctx, selection.ids, paths)
			if err == nil {
				err = ctx.Err()
			}
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				if preview != nil {
					preview.Close()
				}
				a.notice(err)
				return
			}
			if export {
				a.c.Toast(fmt.Sprintf("已导出 %s 首，共 %d 份 · %s", count(selection.n), n, filepath.Base(path)))
				return
			}
			if preview.Tracks == 0 {
				preview.Close()
				a.c.Toast("所选文件与表格没有差异")
				return
			}
			a.tableReview.Set(preview)
		})
	}()
}

func (a *App) importTable(p *library.TablePreview) {
	if a.tableReview.Peek() != p || !a.canWrite() {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在载入表格差异…")
	go func() {
		defer cancel()
		err := a.journal.flush()
		var ids []int64
		if err == nil {
			ids, err = a.db.ImportPreview(ctx, p)
		}
		p.Close()
		a.c.Post(func() {
			a.tableReview.Set(nil)
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				a.notice(err)
				return
			}
			a.draftSeq++
			for _, id := range ids {
				a.drafts[id] = draft{onDisk: true}
				a.dirty.Add(id)
			}
			a.forgetHistory(ids)
			a.clearChecks()
			a.search.Set("")
			a.filter.Set("dirty")
			if a.active.Peek() == ids[0] {
				a.load(ids[0])
			} else {
				a.active.Set(ids[0])
			}
			a.refresh(0, true)
			a.c.Toast(fmt.Sprintf("已将 %s 首的差异载入草稿，保存前可逐项检查", count(len(ids))))
		})
	}()
}

// For long lyrics put the first actual difference in view, even when it is
// near the end. Avoid allocating a rune slice for the whole document.
func diffExcerpt(x, y string) (string, string) {
	i := 0
	for i < len(x) && i < len(y) && x[i] == y[i] {
		i++
	}
	start := max(0, i-54)
	if start < 45 {
		start = 0
	}
	text := func(v string) string {
		if len(v) == 0 {
			return "（空）"
		}
		if start == 0 {
			return shorten(v)
		}
		j := start
		for j > 0 && !utf8.RuneStart(v[j]) {
			j--
		}
		return "…" + shorten(v[j:])
	}
	return text(x), text(y)
}
func (a *App) tableDialog(p *library.TablePreview, panel ui.Element) {
	importing := false
	dismiss := func() {
		if !importing {
			a.tableReview.Set(nil)
		}
	}
	ui.OnCleanup(func() {
		if !importing {
			p.Close()
		}
	})
	panel.Style(s.Width(796), s.MaxWidth(s.Percent(94)), s.Height(544), s.MaxHeight(s.Percent(89)), s.Padding(22), s.Gap(12), s.Radius(14), enter)
	dialogTitle("table-2", "核对表格差异", dismiss)
	ui.Text(fmt.Sprintf("已核对 %s 首，%s 首有变化，共 %s 个字段。确认后载入草稿，保存时再写入音乐文件。", count(p.Rows), count(p.Tracks), count(p.Fields))).Style(caption)
	seq := ui.NewSignal(1)
	ui.DynamicOn(seq.Get, func(page int) {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		v := ui.NewSignal[*library.TableDiff](nil)
		go func() {
			d, err := p.Diff(ctx, page)
			a.c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					a.notice(err)
					dismiss()
					return
				}
				v.Set(&d)
			})
		}()
		ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			tool("arrow-left", "上一首差异", func() { seq.Set(page - 1) }).Disabled(page == 1)
			ui.Text(fmt.Sprintf("%d / %d", page, p.Tracks)).Style(caption)
			tool("arrow-right", "下一首差异", func() { seq.Set(page + 1) }).Disabled(page >= p.Tracks)
			ui.Text(func() string {
				if d := v.Get(); d != nil {
					return d.Name
				}
				return ""
			}).Style(label, grow)
		})
		ui.Box().Style(grow, border, s.Radius(7), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				d := v.Get()
				if d == nil {
					ui.Spinner()
					return
				}
				ui.Row().Style(s.Padding(8, 12), s.Gap(12), s.NoShrink(true), s.Background(tint)).Children(func() {
					ui.Text("字段").Style(caption, s.Width(88))
					for _, title := range []string{"文件原值", "表格新值"} {
						ui.Text(title).Style(caption, grow)
					}
				})
				ui.ScrollView().Style(grow).Children(func() {
					for _, k := range slices.Sorted(maps.Keys(d.After)) {
						before, after := diffExcerpt(strings.Join(d.Before[k], " · "), strings.Join(d.After[k], " · "))
						ui.Row().Style(rowline, s.Padding(10, 12), s.Gap(12), s.NoShrink(true), s.Align(s.Start)).Children(func() {
							ui.Text(fieldName(k)).Style(caption, s.Width(88)).Tooltip(k)
							ui.Text(before).Style(grow, s.FontSize(13), s.LineHeight(1.5), s.TextColor(muted))
							ui.Text(after).Style(grow, s.FontSize(13), s.LineHeight(1.5), s.TextColor(body))
						})
					}
				})
			})
		})
	})
	ui.Row().Style(s.NoShrink(true), s.Gap(9), s.Justify(s.End)).Children(func() {
		action("", "取消", button, dismiss)
		action("", "载入草稿", primary, func() {
			if !importing && a.canWrite() {
				importing = true
				a.importTable(p)
			}
		})
	})
}
