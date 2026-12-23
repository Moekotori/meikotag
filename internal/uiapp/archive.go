package uiapp

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const archiveMode = "目录归档预览"
const archivePattern = "{专辑艺术家|艺术家}/[{年份} - ]{专辑}/[CD {碟号:02}]/[{音轨号:02} - ]{曲名|文件名}"

type archiveDisplay struct {
	root string
	rows []library.ArchiveImpact
}

func (a *App) archiveDialog(w *organizer, panel ui.Element) {
	if w.archive == nil {
		w.archive = &archiveDisplay{}
	}
	if w.archive.rows != nil {
		a.archiveReport(w, panel)
		return
	}
	panel.Style(s.Width(756))
	root, extra := ui.NewSignal(w.archive.root), ui.NewSignal(w.playlistDir)
	text := ui.NewSignal(first(w.text, archivePattern))
	ui.Text("只读检查所选曲目的拟归档路径。会合并现有草稿，不创建目录，不移动歌曲、附件或备份。").Style(caption, s.SingleLine(false), s.NoShrink(true))
	ui.TextInput(text).Label("归档目录模板").Style(fieldStyle)
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		for _, preset := range []struct{ name, value string }{
			{"专辑与分碟", archivePattern},
			{"原声与目录号", "{专辑艺术家|艺术家}/[{目录号} - ]{专辑}/[{碟号}-][{音轨号:02} ]{曲名|文件名}"},
			{"作品与乐章", "{作曲|专辑艺术家|艺术家}/{作品|专辑}/[{乐章号|音轨号:02} - ]{乐章|曲名|文件名}"},
			{"保留文件名", "{专辑|艺术家}/{文件名}"},
		} {
			action("", preset.name, ghost, func() { text.Set(preset.value) }).Style(smallStyle)
		}
	})
	ui.Text("用 / 分层，方括号内缺字段时省略整段，竖线分隔候补字段。自动保留扩展名。").Style(caption, s.SingleLine(false), s.NoShrink(true))
	for _, v := range []struct {
		name  string
		value *ui.Signal[string]
		hint  string
	}{
		{"归档根目录", root, "必选，检查此目录下的拟归档路径"},
		{"额外歌单目录", extra, "可选，包含子目录"},
	} {
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			action("folder-open", v.name, button, func() {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择" + v.name, Directory: true})
				if err != nil {
					a.notice(err)
					return
				}
				if len(dirs) > 0 {
					v.value.Set(filepath.Clean(dirs[0]))
				}
			}).Style(s.Width(151))
			ui.Text(func() string { return first(v.value.Get(), v.hint) }).Style(caption, grow, s.SingleLine(true)).Tooltip(v.value.Get)
			ui.Show(func() bool { return v.value.Get() != "" }, func() { tool("x", "清除"+v.name, func() { v.value.Set("") }) })
		})
	}
	ui.Text("自动检查歌曲目录、上一级和常用歌单文件夹。会列出对歌词、图片、备份与 ECHO 路径的影响。").Style(caption, s.SingleLine(false), s.NoShrink(true))
	ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("list-checks", "检查目录与关联", func() {
			template, err := organize.CompileArchive(text.Peek())
			if err != nil {
				a.notice(err)
				return
			}
			w.text, w.playlistDir, w.archive.root = text.Peek(), extra.Peek(), root.Peek()
			a.checkArchive(w, template)
		}, func() bool { return root.Get() == "" })
	})
}

func (a *App) checkArchive(w *organizer, tpl *organize.ArchiveTemplate) {
	if !a.canWrite() {
		return
	}
	source := a.fieldSource()
	a.organizer.Set(nil)
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在核对目录、外置附件、备份与歌单…")
	go func() {
		defer cancel()
		targets := make([]library.ArchiveTarget, 0, len(w.ids))
		err := a.journal.flush()
		if err == nil {
			err = source.walk(ctx, library.IDs(w.ids), true, func(t media.Summary, tags media.Tags, e error) error {
				d, has := source.drafts[t.ID]
				if e == nil && d.onDisk {
					full, err := readDraft(ctx, a.db, t.ID)
					if err != nil {
						return err
					}
					_, tags, e = mergedFields(t, tags, full)
				}
				req := library.ArchiveTarget{Track: t, Draft: has}
				if e == nil {
					req.To, e = tpl.Destination(w.archive.root, media.Record{Summary: t, Tags: tags})
				}
				if e != nil {
					req.Problem = e.Error()
				}
				targets = append(targets, req)
				return nil
			})
		}
		var rows []library.ArchiveImpact
		if err == nil {
			rows, err = a.db.InspectArchive(ctx, w.archive.root, w.playlistDir, targets)
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if a.ctx.Err() != nil {
				return
			}
			if err == nil {
				w.archive.rows = rows
			} else if !errors.Is(err, context.Canceled) {
				a.notice(err)
			}
			a.organizer.Set(w)
		})
	}()
}

func archiveTable(rows []library.ArchiveImpact) (string, error) {
	var buf bytes.Buffer
	csvOut := csv.NewWriter(&buf)
	csvOut.Comma = '\t'
	_ = csvOut.Write([]string{"原始路径", "拟归档路径", "问题", "关联影响"})
	for _, v := range rows {
		if err := csvOut.Write([]string{v.From, v.To, strings.Join(v.Issues, " / "), strings.Join(v.Notes, " / ")}); err != nil {
			return "", err
		}
		csvOut.Flush()
		if buf.Len() > 4<<20 {
			return "", errors.New("报告超过 4 MiB，请缩小选区")
		}
	}
	return buf.String(), csvOut.Error()
}
func (a *App) archiveReport(w *organizer, panel ui.Element) {
	panel.Style(s.Width(952), s.Height(652))
	rows := w.archive.rows
	withIssue := 0
	for _, r := range rows {
		if len(r.Issues) > 0 {
			withIssue++
		}
	}
	only := ui.NewSignal(false)
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(fmt.Sprintf("只读报告  ·  共 %d 首，%d 首需核对", len(rows), withIssue)).Style(subhead, grow)
		ui.Checkbox(only, "只看需核对").Disabled(func() bool { return withIssue == 0 })
	})
	ui.DynamicOn(only.Get, func(filter bool) {
		var ids []int
		for i, r := range rows {
			if !filter || len(r.Issues) > 0 {
				ids = append(ids, i)
			}
		}
		if len(ids) == 0 {
			ui.Text("没有需要核对的项目").Style(caption)
			return
		}
		current := ui.NewSignal(ids[0])
		ui.Row().Style(grow, s.Gap(18), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Width(s.Percent(39)), border, s.Radius(6), s.Overflow(s.Clip)).Children(func() {
				list := ui.List(ids, func(i int) string { return fmt.Sprint(i) }, func(i int, row ui.ListRow) {
					v := rows[i]
					active := func() bool { return current.Get() == i }
					ui.Column().Style(s.Height(66), s.Justify(s.Center), s.Padding(0, 12), s.Gap(6), rowline, s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), s.Cursor(s.CursorPointer)).OnClick(func() { current.Set(i) }).Children(func() {
						ui.Text(filepath.Base(v.From)).Style(label, s.SingleLine(true), s.When(active, s.TextColor(blue))).Tooltip(v.From)
						if len(v.Issues) > 0 {
							ui.Text(v.Issues[0]).Style(caption, s.TextColor(amber), s.SingleLine(true))
						} else {
							ui.Text(filepath.Base(v.To)).Style(caption, s.SingleLine(true)).Tooltip(v.To)
						}
					})
				}).RowHeight(66)
				list.Style(grow).Label("目录归档清单")
			})
			ui.DynamicOn(current.Get, func(i int) {
				v := rows[i]
				ui.ScrollView().Style(grow, s.Gap(9)).Children(func() {
					ui.Text("原始路径").Style(label)
					ui.Text(v.From).Style(caption).Tooltip(v.From)
					ui.Text("拟归档路径").Style(label)
					ui.Text(first(v.To, "无法生成")).Style(caption).Tooltip(v.To)
					for _, problem := range v.Issues {
						ui.Text(problem).Style(caption, s.TextColor(amber)).Tooltip(problem)
					}
					ui.Text("关联影响").Style(label)
					for _, note := range v.Notes {
						ui.Text(note).Style(caption).Tooltip(note)
					}
				})
			})
		})
	})
	ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
		action("arrow-left", "调整模板", ghost, func() { next := *w; next.archive = &archiveDisplay{root: w.archive.root}; a.organizer.Set(&next) })
		ui.Spacer()
		action("table-2", "复制全部报告", button, func() {
			go func() {
				raw, err := archiveTable(rows)
				a.c.Post(func() {
					if a.organizer.Peek() != w {
						return
					}
					if err != nil {
						a.notice(err)
						return
					}
					a.c.Clipboard().SetText(raw)
					a.c.Toast("已复制目录归档报告")
				})
			}()
		})
		action("", "关闭", primary, func() { a.organizer.Set(nil) })
	})
}
