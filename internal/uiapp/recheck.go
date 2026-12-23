package uiapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

func (a *App) checkIndex(set trackSet) {
	if set.n == 0 || !a.canWrite() {
		return
	}
	a.ask("核对 "+count(set.n)+" 首歌曲的文件标签？", "读取实际文件，更新本地索引和缺失统计。已核对且没有变化的文件会跳过。可以随时停止，音乐和外部曲库保持原样。", "开始核对", func() {
		if !a.canWrite() {
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		a.scanCancel = cancel
		a.scanning.Set(true)
		a.status.Set("准备核对文件…")
		go func() {
			defer cancel()
			p, err := a.db.RecheckStream(ctx, set.ids, func(p library.Progress) {
				msg := fmt.Sprintf("正在核对 %s / %s  ·  更新 %s 首  ·  失败 %s 首", count(p.Seen+p.Blocked), count(set.n), count(p.Stored), count(p.Failed))
				a.c.Post(func() { a.status.Set(msg) })
			})
			a.c.Post(func() {
				a.scanning.Set(false)
				a.status.Set("")
				a.clearChecks()
				if e := a.current.Peek(); e != nil && !a.dirty.PeekHas(e.record.ID) && !a.player.playing.Peek() {
					a.load(e.record.ID)
				}
				a.refresh(0, false)
				msg := fmt.Sprintf("已更新 %s 首  ·  未变化 %s 首  ·  失败 %s 首", count(p.Stored), count(p.Skipped), count(p.Failed))
				if p.Blocked > 0 {
					msg += fmt.Sprintf(" · 已隐藏 %d 首音游歌曲", p.Blocked)
				}
				if p.Lost > 0 {
					msg += fmt.Sprintf(" · 文件缺失 %d 首", p.Lost)
				}
				if errors.Is(err, context.Canceled) {
					msg = "已停止核对 · " + msg
				} else if err != nil {
					a.notice(err)
					return
				}
				a.c.AddToast(ui.Toast{Title: msg, Description: p.LastError})
			})
		}()
	})
}
