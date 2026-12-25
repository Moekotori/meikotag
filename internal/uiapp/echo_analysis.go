package uiapp

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

func (a *App) analyzeSelected() {
	if a.hideEcho.Peek() || !a.canWrite() {
		return
	}
	ids := a.selectedIDs()
	if len(ids) == 0 {
		a.c.Toast("请先选择歌曲")
		return
	}
	a.echoStart = echo.Source{}
	if e := a.current.Peek(); e != nil {
		for _, d := range e.echo {
			if d.Warning == "" {
				a.echoStart = echo.Source{Name: d.Name, Path: d.Ref.Source}
				break
			}
		}
	}
	a.echoSelection = ids
	a.openEcho.Set(true)
}

func (a *App) runEchoAnalysis(req *echoAnalysisRequest, opts echo.AnalysisOptions) {
	if a.hideEcho.Peek() || !a.canWrite() {
		return
	}
	if len(req.ids) != 1 && a.choices.EchoAnalysisWorkers != opts.Workers {
		a.choices.EchoAnalysisWorkers = opts.Workers
		a.savePrefsSoon()
	}
	opts.Workers = opts.WorkerCount()
	if req.ids != nil {
		opts.Workers = min(opts.Workers, len(req.ids))
	}
	status := "ECHO 分析"
	if req.ids == nil && req.scope.Kind == "all" {
		status = "ECHO 全库分析"
	}
	if opts.Workers > 1 {
		status += " · 最多 " + count(opts.Workers) + " 首并发"
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	a.scanning.Set(true)
	a.status.Set(status + " · 正在准备…")
	go func() {
		defer cancel()
		var selection iter.Seq2[echo.Ref, error]
		if req.ids != nil {
			selection = a.db.LinkEchoSelection(ctx, req.src.Path, req.ids, false)
		}
		p, err := echo.Analyze(ctx, req.src, req.scope, opts, selection, func(p echo.Progress) {
			msg := fmt.Sprintf("%s · 已检查 %s 首 · %s · 失败 %s", status, count(p.Seen), analysisCounts(opts, p), count(p.Failed))
			a.c.Post(func() { a.status.Set(msg) })
		})
		a.c.Post(func() {
			a.scanning.Set(false)
			a.status.Set("")
			title := "ECHO 分析完成"
			if errors.Is(err, context.Canceled) {
				title = "已停止 ECHO 分析"
			} else if err != nil {
				title = "ECHO 分析中断"
				p.LastError = err.Error()
			}
			msg := fmt.Sprintf("%s · 跳过 %d · 未测全 %d · 失败 %d", analysisCounts(opts, p), p.Skipped, p.Uncertain, p.Failed)
			if p.LastError != "" {
				msg += "\n" + p.LastError
			} else if p.Uncertain > 0 {
				msg += "\n未取得可靠结果的字段已留空"
			}
			if p.Unmatched > 0 {
				msg += fmt.Sprintf("\n%d 首未匹配，请核对曲库、增量扫描后重新关联", p.Unmatched)
			} else if err == nil && p.Skipped == p.Seen {
				msg += "\n所选项目已有结果，或曲库中没有符合条件的本地歌曲"
			}
			a.c.AddToast(ui.Toast{Title: title, Description: msg, Timeout: 10 * time.Second})
			if req.ids != nil || p.BPM+p.Loudness > 0 {
				a.refreshEchoDetail()
			}
		})
	}()
}

func analysisCounts(fields echo.AnalysisOptions, p echo.Progress) string {
	switch {
	case fields.BPM && fields.Loudness:
		return "已写回 BPM " + count(p.BPM) + " 首、响度 " + count(p.Loudness) + " 首"
	case fields.BPM:
		return "已写回 BPM " + count(p.BPM) + " 首"
	default:
		return "已写回响度 " + count(p.Loudness) + " 首"
	}
}

// Refresh only ECHO data, preserving the current draft and playback position.
func (a *App) refreshEchoDetail() {
	if e := a.current.Peek(); e != nil {
		a.reloadEchoDetails(e)
	}
}

func (a *App) linkEchoSelected(src echo.Source, ids []int64) {
	if a.hideEcho.Peek() || !a.canWrite() || len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	a.scanning.Set(true)
	a.status.Set("正在核对 ECHO 曲目…")
	go func() {
		defer cancel()
		var last time.Time
		var seen, matched int
		var err error
		for ref, e := range a.db.LinkEchoSelection(ctx, src.Path, ids, true) {
			if e != nil {
				err = e
				break
			}
			seen++
			if ref.ID != "" {
				matched++
			}
			if time.Since(last) > 180*time.Millisecond {
				msg := "正在关联 ECHO · " + count(seen) + " / " + count(len(ids))
				a.c.Post(func() { a.status.Set(msg) })
				last = time.Now()
			}
		}
		a.c.Post(func() {
			a.scanning.Set(false)
			a.status.Set("")
			a.refreshEchoDetail()
			title := "ECHO 关联完成"
			msg := fmt.Sprintf("已匹配 %d 首 · 跳过 %d 首", matched, seen-matched)
			if errors.Is(err, context.Canceled) {
				title = "已停止关联"
			} else if err != nil {
				title = "ECHO 关联中断"
				msg += "\n" + err.Error()
			} else if seen > matched {
				msg += "\n请核对曲库，并在 ECHO 中增量扫描后重试"
			}
			a.c.AddToast(ui.Toast{Title: title, Description: msg, Timeout: 7 * time.Second})
		})
	}()
}
