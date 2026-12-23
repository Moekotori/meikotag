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

func (a *App) confirmAnalysis(src echo.Source, scope echo.Scope, ids []int64) {
	if a.hideEcho.Peek() || !a.canWrite() {
		return
	}
	detail := scope.Name + "\n" + src.Path + "\n\n"
	if len(ids) > 0 {
		detail += "未关联的歌曲将按完整路径匹配，关联保存在 MeikoTag。\n"
	}
	a.ask("分析并回传 ECHO？", detail+"仅补全缺失的 BPM 和响度，不修改音乐文件。节拍不可靠时留空。已回传的结果在停止后保留。", "开始分析", func() {
		if a.hideEcho.Peek() || !a.canWrite() {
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
				selection = a.db.LinkEchoSelection(ctx, src.Path, ids, false)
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
				} else if p.Uncertain > 0 {
					msg += "\n节拍不可靠或响度无效的字段已留空"
				}
				if p.Unmatched > 0 {
					msg += fmt.Sprintf("\n%d 首未匹配，请核对曲库、增量扫描后重新关联", p.Unmatched)
				} else if p.Seen > 0 && p.Skipped == p.Seen {
					msg += "\n已有结果或没有符合条件的关联曲目"
				}
				a.c.AddToast(ui.Toast{Title: title, Description: msg, Timeout: 10 * time.Second})
				if len(ids) > 0 || p.BPM+p.Loudness > 0 {
					a.refreshEchoDetail()
				}
			})
		}()
	})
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
