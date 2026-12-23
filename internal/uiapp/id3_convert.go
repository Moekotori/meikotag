package uiapp

import (
	"context"
	"meikotag/internal/media"
)

func (a *App) convertID3(e *editor, target byte) {
	if !a.canWrite() || e != a.current.Peek() || e.stale || !e.patch.Empty() || e.lyricsOnly {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在检查 ID3 兼容性…")
	r := e.record
	go func() {
		defer cancel()
		patch, summary, err := media.PrepareID3(ctx, r, target)
		a.c.Post(func() {
			a.jobCancel = nil
			a.writing.Set(false)
			a.status.Set("")
			if a.current.Peek() != e || !e.patch.Empty() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			a.ask("确认转换标签版本？", summary+"\n将直接保存并保留一版原文件。", "备份并转换", func() {
				if e.patch.Empty() {
					a.savePrepared(e, patch, true)
				}
			})
		})
	}()
}
