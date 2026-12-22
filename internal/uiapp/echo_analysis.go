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
	if !a.canWrite() {
		return
	}
	ids := a.selectedIDs()
	if len(ids) == 0 {
		a.c.Toast("请先选择已关联 ECHO 的曲目")
		return
	}
	a.echoStart = echo.Source{}
	if e := a.current.Peek(); e != nil && len(e.echo) > 0 {
		d := e.echo[0]
		a.echoStart = echo.Source{Name: d.Name, Path: d.Ref.Source}
	}
	a.echoSelection = ids
	a.openEcho.Set(true)
}

func (a *App) confirmAnalysis(src echo.Source, scope echo.Scope, ids []int64) {
	if !a.canWrite() {
		return
	}
	a.ask("分析并回传 ECHO？", scope.Name+"\n"+src.Path+"\n\n仅补全缺失的 BPM 和响度，不修改音乐文件。节拍不可靠时留空。已回传的结果在停止后保留。", "开始分析", func() {
		if !a.canWrite() {
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		a.scanCancel = cancel
		a.scanning.Set(true)
		a.status.Set("正在准备 ECHO 分析…")
		go func() {
			defer cancel()
			var selection iter.Seq2[echo.Ref, error]
			if len(ids) > 0 {
				selection = a.db.EchoSelection(ctx, src.Path, ids)
			}
			p, err := echo.Analyze(ctx, src, scope, selection, func(p echo.Progress) {
				msg := fmt.Sprintf("ECHO 分析 · 已检查 %s 首 · BPM %s · 响度 %s · 失败 %s", count(p.Seen), count(p.BPM), count(p.Loudness), count(p.Failed))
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
				msg := fmt.Sprintf("回传 BPM %d 首、响度 %d 首 · 跳过 %d · 未测全 %d · 失败 %d", p.BPM, p.Loudness, p.Skipped, p.Uncertain, p.Failed)
				if p.LastError != "" {
					msg += "\n" + p.LastError
				}
				if p.Seen > 0 && p.Skipped == p.Seen {
					msg += "\n已有结果或没有符合条件的关联曲目"
				}
				a.c.AddToast(ui.Toast{Title: title, Description: msg, Timeout: 10 * time.Second})
				if p.BPM+p.Loudness > 0 {
					a.refreshEchoDetail(src.Path)
				}
			})
		}()
	})
}

// Refresh only ECHO data, preserving the current draft and playback position.
func (a *App) refreshEchoDetail(source string) {
	e := a.current.Peek()
	if e == nil {
		return
	}
	for _, d := range e.echo {
		if d.Ref.Source != source {
			continue
		}
		id := e.record.ID
		go func() {
			details := a.db.EchoDetails(a.ctx, id)
			a.c.Post(func() {
				if e == a.current.Peek() && len(details) > 0 {
					e.echo = details
					e.version.Set(e.version.Peek() + 1)
					e.fields.Set(e.fields.Peek() + 1)
				}
			})
		}()
		return
	}
}
