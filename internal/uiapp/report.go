package uiapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

func (a *App) reopenReport() {
	a.openReport(0)
}

func (a *App) openReport(started int64) {
	if a.writing.Peek() {
		return
	}
	go func() {
		stats, err := a.db.LastBatch(a.ctx)
		a.c.Post(func() {
			if a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			if stats.Started == 0 {
				a.c.Toast("还没有批量处理记录")
				return
			}
			if started != 0 && started != stats.Started {
				a.c.Toast("已有更新的批量报告")
				return
			}
			a.report.Set(&jobReport{BatchStats: stats})
		})
	}()
}

func (a *App) openResult(id int64) {
	if id == 0 {
		return
	}
	a.report.Set(nil)
	a.clearChecks()
	if row := a.ids.Peek().Index(id); row >= 0 && !a.querying.Peek() {
		a.active.Set(id)
		if a.list != nil && a.list.Valid() {
			a.list.ScrollTo(row, s.Center)
		}
		return
	}
	a.revealTarget = id
	a.filter.Set("all")
	a.search.Set("")
	a.refresh(0, false)
}

func (a *App) jobDialog(r *jobReport, panel ui.Element) {
	panel.Style(s.Width(715), s.MaxWidth(s.Percent(92)), s.Height(566), s.MaxHeight(s.Percent(86)), s.Padding(22), s.Gap(13), s.Radius(14), enter)
	name := "批量处理完成"
	if r.Done != r.Total {
		name = "批量处理已停止"
	}
	dialogTitle("check-check", name, func() { a.report.Set(nil) })
	ui.Row().Style(s.NoShrink(true), s.Gap(8)).Children(func() {
		ui.Text(fmt.Sprintf("%s    已处理 %s / %s 首", time.Unix(0, r.Started).Format("2006-01-02 15:04"), count(r.Done), count(r.Total))).Style(caption, grow)
		if r.next != nil {
			action("arrow-right", "继续核对后续 "+count(len(r.next.ids))+" 首", gentle, func() {
				if a.report.Peek() == r && a.canWrite() {
					a.report.Set(nil)
					a.preparePlan(*r.next)
				}
			}).Style(smallStyle).Tooltip("保留未保存的草稿，打开下一批预览")
		}
	})
	if r.Issue != "" {
		ui.Text(r.Issue).Style(s.TextColor(danger), s.FontSize(13))
	}
	if r.ToRepair > 0 {
		action("refresh-cw", "修复所有待更新索引（本批 "+count(r.ToRepair)+" 首）", gentle, func() { a.repairIndexes() }).Tooltip("只读取歌曲并修复曲库索引，不会再次写入音频")
	}
	type page struct{ state, num int }
	initial := page{}
	names := []string{"已处理", "已写入", "已跳过", "失败", "未处理", "待手选"}
	sizes := []int{r.Done, r.Written, r.Skipped, r.Failed, r.Total - r.Done, r.ToReview}
	colors := []s.Color{body, green, muted, danger, blue, amber}
	if r.Options != "" && r.Total > r.Done {
		initial.state = library.Pending
	} else if r.ToReview > 0 && r.Failed == 0 {
		initial.state = library.MatchReview
	}
	sel := ui.NewSignal(initial)
	ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		for i, n := range names {
			if i == library.Pending && (r.Options == "" || sizes[i] <= 0) || i == library.MatchReview && r.ToReview == 0 {
				continue
			}
			action("", n+"  "+count(sizes[i]), ghost, func() { sel.Set(page{state: i}) }).Style(smallStyle, s.When(func() bool { return sel.Get().state == i }, s.Background(tint), s.TextColor(blue)))
		}
	})
	ui.DynamicOn(sel.Get, func(p page) {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		data := ui.NewSignalFunc([]library.OutcomeRow(nil), nil)
		go func() {
			rows, err := a.db.ReportPage(ctx, r.Started, p.state, p.num)
			a.c.Post(func() {
				if ctx.Err() == nil {
					if err != nil {
						a.notice(err)
					}
					data.Set(rows)
				}
			})
		}()
		ui.Box().Style(grow, border, s.Radius(7), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				rows := data.Get()
				if len(rows) == 0 {
					ui.Box().Style(grow, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if rows == nil {
							ui.Spinner()
						} else {
							ui.Text("没有对应记录").Style(label)
						}
					})
					return
				}
				ui.ScrollView().Style(grow).Children(func() {
					for _, row := range rows {
						review := row.State == library.Skipped && strings.HasPrefix(row.Note, reviewPrefix)
						labelText := "定位 " + row.Title
						if review {
							labelText = "手选 " + row.Title
						}
						ui.Button("").Label(labelText).Style(ghost, rowline, s.Radius(0), s.Height(47), s.NoShrink(true), s.Padding(0, 12), s.Gap(12)).Disabled(row.ID == 0).OnClick(func() {
							if review && !a.dirty.PeekHas(row.ID) {
								a.reviewReportMatch(r, row.ID)
								return
							}
							a.openResult(row.ID)
						}).Children(func() {
							ui.Text(names[row.State]).Style(caption, s.TextColor(colors[row.State]), s.Width(46), s.NoShrink(true))
							ui.Text(row.Title).Style(label, s.Width(s.Percent(36))).Tooltip(row.Path)
							ui.Text(strings.TrimPrefix(row.Note, reviewPrefix)).Style(caption, grow).Tooltip(row.Note)
							if review {
								ui.Text(func() string {
									if a.dirty.Has(row.ID) {
										return "已暂存"
									}
									return "手选"
								}).Style(subhead, s.TextColor(blue), s.NoShrink(true))
							}
							icon("chevron-right", 14).Style(s.TextColor(muted))
						})
					}
				})
			})
		})
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			pages := max(1, (sizes[p.state]+library.ReportPageSize-1)/library.ReportPageSize)
			tool("arrow-left", "上一页", func() { sel.Set(page{p.state, p.num - 1}) }).Disabled(p.num == 0)
			ui.Text(fmt.Sprintf("%d / %d", p.num+1, pages)).Style(caption)
			tool("arrow-right", "下一页", func() { sel.Set(page{p.state, p.num + 1}) }).Disabled(p.num+1 >= pages)
			ui.Spacer()
			action("list-checks", "选中这组曲目", gentle, func() { a.selectReport(r, p.state, names[p.state]) }).Disabled(sizes[p.state] == 0).Style(smallStyle).Tooltip("选中当前分组的全部页面，文件写入前仍需核对")
			if r.Options != "" && (r.Done < r.Total || r.Failed > 0) {
				if r.Failed > 0 {
					action("refresh-cw", "重试失败项", ghost, func() { a.resumeJob(r, true) }).Style(smallStyle)
				}
				if r.Done < r.Total {
					action("list-restart", "继续未完成项", gentle, func() { a.resumeJob(r, false) }).Style(smallStyle)
				}
			} else if p.state == library.MatchReview {
				ui.Text("点击手选，结果先存入草稿").Style(caption)
			} else {
				ui.Text("点击曲目定位到文件").Style(caption)
			}
			action("", "完成", primary, func() { a.report.Set(nil) })
		})
	})
}
