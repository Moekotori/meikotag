package uiapp

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/echo"
	"meikotag/internal/library"
)

const portraitHint = "在 ECHO「艺术家」页点右上角「…」，开启「头像优先」并刷新。"
const portraitTip = "只补缺失的头像 · 按艺人名查询网易云音乐和 Deezer。" + portraitHint

func (a *App) portraitAction(src echo.Source) ui.Element {
	return action("artist", "补全艺人头像", gentle, func() { a.wholePortraits(src) }).
		Disabled(a.echoBusy).
		Tooltip(portraitTip)
}

func (a *App) wholePortraits(src echo.Source) {
	if src.Path != "" {
		a.fillPortraits(src, echo.Scope{Kind: "all"}, nil)
		return
	}
	last := a.choices.EchoPath
	go func() {
		found, _ := discoverEchoSources(last)
		a.c.Post(func() {
			if a.ctx.Err() != nil || a.hideEcho.Peek() || a.dialogOpen() || a.scanning.Peek() || a.writing.Peek() {
				return
			}
			if len(found) == 1 {
				a.wholePortraits(found[0])
				return
			}
			a.openEchoFrom(echo.Source{})
		})
	}()
}

func (a *App) fillPortraits(src echo.Source, scope echo.Scope, ids []int64) {
	if a.hideEcho.Peek() || !a.canWrite() {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	a.scanning.Set(true)
	a.status.Set("正在查找缺少头像的艺人…")
	a.c.AddToast(ui.Toast{Title: "正在补全艺人头像", Description: portraitHint, Timeout: 6 * time.Second})
	db, online := a.db, a.online
	go func() {
		defer cancel()
		paths := portraitPaths(ctx, db, ids)
		lookup := func(ctx context.Context, name string) ([]byte, error) {
			data, err := online.ArtistPortrait(ctx, name)
			if err != nil || len(data) == 0 {
				return nil, err
			}
			return artwork.Adjust(ctx, data, artwork.Adjustments{Square: true, Longest: 560, Format: "png"}, 4<<20)
		}
		p, err := echo.FillPortraits(ctx, src, scope, paths, lookup, func(p echo.PortraitProgress) {
			msg := fmt.Sprintf("ECHO 艺人头像 · 已检查 %d 位 · 已补全 %d 位", p.Seen, p.Saved)
			a.c.Post(func() { a.status.Set(msg) })
		})
		a.c.Post(func() {
			a.scanning.Set(false)
			a.status.Set("")
			a.c.AddToast(portraitResult(p, err))
		})
	}()
}

func portraitPaths(ctx context.Context, db *library.Store, ids []int64) iter.Seq2[string, error] {
	if ids == nil {
		return nil
	}
	return func(yield func(string, error) bool) {
		for rest := ids; len(rest) > 0; {
			page := rest[:min(128, len(rest))]
			rest = rest[len(page):]
			tracks, err := db.Page(ctx, page)
			if err != nil {
				yield("", err)
				return
			}
			for _, id := range page {
				if !yield(tracks[id].Path, nil) {
					return
				}
			}
		}
	}
}

func portraitResult(p echo.PortraitProgress, err error) ui.Toast {
	title := "已完成艺人头像补全"
	msg := fmt.Sprintf("已补全 %d 位 · 已有 %d 位 · 未匹配 %d 位 · 失败 %d 位", p.Saved, p.Existing, p.Unmatched, p.Failed)
	switch {
	case errors.Is(err, context.Canceled):
		title = "已停止补全艺人头像"
	case err != nil:
		title = "艺人头像补全中断"
		msg += "\n" + err.Error()
	case p.Seen == 0:
		msg = "所选范围内没有匹配的本地艺人"
	case p.LastError != "":
		msg += "\n" + p.LastError
	}
	if p.Saved+p.Existing > 0 {
		msg += "\n" + portraitHint
	}
	return ui.Toast{Title: title, Description: msg, Timeout: 10 * time.Second}
}
