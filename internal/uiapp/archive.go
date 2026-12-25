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

const archiveMode = "目录归档"
const archivePattern = "{专辑艺术家|艺术家}/[{年份} - ]{专辑}/[CD {碟号:02}]/[{音轨号:02} - ]{曲名|文件名}"

type archiveDisplay struct {
	root string
	rows []library.ArchiveImpact
	move bool
	plan *library.ArchivePlan
}

func (a *App) archiveDialog(w *organizer, panel ui.Element) {
	if w.archive == nil {
		w.archive = &archiveDisplay{}
	}
	if w.archive.rows != nil {
		a.archiveReport(w, panel)
		return
	}
	panel.Style(s.Width(756), s.Gap(12))
	root, extra := ui.NewSignal(w.archive.root), ui.NewSignal(w.playlistDir)
	text := ui.NewSignal(first(w.text, archivePattern))
	move := ui.NewSignal(w.archive.move)
	ui.Text("先检查目录与附件，确认后执行。模板可使用草稿字段，音频只带磁盘上已保存的标签。").Style(caption, s.SingleLine(false), s.NoShrink(true))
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
	ui.Checkbox(move, "移动并保留备份（默认只复制）").Label("移动并保留备份")
	ui.Text(func() string {
		if move.Get() {
			return "源文件将移入原目录的备份文件夹，更新曲库和已发现的歌单。关联 ECHO 的文件只允许复制。"
		}
		return "原件和曲库路径保持不变。一起复制外置歌词、独立标签、共享封面与引用到所选歌曲的歌单和 CUE。"
	}).Style(caption, s.SingleLine(false), s.MaxLines(3), s.NoShrink(true))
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
			w.archive.move = move.Peek()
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
		var plan *library.ArchivePlan
		if err == nil && len(targets) != len(w.ids) {
			err = errors.New("选区在检查过程中发生变化")
		}
		if err == nil {
			plan, err = a.db.PlanArchive(ctx, w.archive.root, w.playlistDir, targets, w.archive.move)
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if a.ctx.Err() != nil {
				return
			}
			if err == nil {
				w.archive.plan = plan
				w.archive.rows = plan.Rows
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
	mode := "复制"
	if w.archive.move {
		mode = "移动"
	}
	only := ui.NewSignal(false)
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(fmt.Sprintf("%s预览  ·  %d 首，%d 项文件操作，%d 首需核对", mode, len(rows), w.archive.plan.Count(), withIssue)).Style(subhead, grow)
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
		action("arrow-left", "调整模板", ghost, func() {
			next := *w
			next.archive = &archiveDisplay{root: w.archive.root, move: w.archive.move}
			a.organizer.Set(&next)
		})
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
		action("", "关闭", ghost, func() { a.organizer.Set(nil) })
		action("folder-input", "执行"+mode+"…", primary, func() { a.confirmArchive(w) }).Disabled(func() bool { return !w.archive.plan.Ready() || a.writing.Get() })
	})
}
