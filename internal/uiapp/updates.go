package uiapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/update"
)

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	checking
	installing
	installed
)

type updatePanel struct {
	source, mirror      *ui.Signal[string]
	open, auto          *ui.Signal[bool]
	phase               *ui.Signal[updatePhase]
	release             *ui.Signal[*update.Release]
	message             *ui.Signal[string]
	cancel              context.CancelFunc
	checked, background bool
}

func newUpdatePanel(pref func(string) string) *updatePanel {
	id := pref("updateSource")
	if id != update.ProxyCom && id != update.ProxyOrg && id != update.Custom {
		id = update.Direct
	}
	return &updatePanel{
		source: ui.NewSignal(id), mirror: ui.NewSignal(pref("updateMirror")),
		open: ui.NewSignal(false), auto: ui.NewSignal(pref("autoUpdate") != "false"),
		phase: ui.NewSignal(updateIdle), release: ui.NewSignal[*update.Release](nil),
		message: ui.NewSignal("从 GitHub 获取正式版，确认后下载并安装。"),
	}
}

func (a *App) autoUpdateChanged() {
	a.savePrefs()
	u := a.updates
	if u.auto.Peek() {
		a.checkUpdate(true)
	} else if u.phase.Peek() == checking && u.background {
		u.cancel()
	}
}

func (a *App) checkUpdate(background bool) {
	u := a.updates
	if u.phase.Peek() != updateIdle {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	u.cancel, u.checked, u.background = cancel, true, background
	u.release.Set(nil)
	u.phase.Set(checking)
	u.message.Set("正在检查 GitHub 更新…")
	go func() {
		r, err := update.Check(ctx, Version)
		a.c.Post(func() {
			defer cancel()
			if a.ctx.Err() != nil {
				return
			}
			u.phase.Set(updateIdle)
			switch {
			case ctx.Err() != nil:
				u.message.Set("已取消检查")
			case errors.Is(err, update.ErrNoRelease):
				u.message.Set(err.Error())
			case err != nil:
				u.message.Set("无法获取 GitHub 官方版本信息，请稍后重试。")
			case r == nil:
				u.message.Set("已是最新版本")
			default:
				u.release.Set(r)
				u.message.Set("发现新版本 v" + r.Version)
				if background && !a.aboutVisible() {
					a.c.Toast("MeikoTag v" + r.Version + " 已发布，在「关于」中查看更新")
				}
			}
		})
	}()
}

func (a *App) installUpdate() {
	u := a.updates
	r := u.release.Peek()
	if r == nil || u.phase.Peek() != updateIdle {
		return
	}
	source := update.Source{ID: u.source.Peek(), Prefix: u.mirror.Peek()}
	ctx, cancel := context.WithCancel(a.ctx)
	u.cancel = cancel
	u.phase.Set(installing)
	u.message.Set("正在下载 v" + r.Version + "…")
	go func() {
		defer cancel()
		err := r.Install(ctx, source, func(percent int) {
			a.c.Post(func() {
				if percent < 100 {
					u.message.Set(fmt.Sprintf("正在下载更新 · %d%%", percent))
				} else {
					u.message.Set("正在校验并安装…")
				}
			})
		})
		a.c.Post(func() {
			if a.ctx.Err() != nil {
				return
			}
			if err != nil {
				u.phase.Set(updateIdle)
				if errors.Is(err, context.Canceled) {
					u.message.Set("已取消更新")
				} else {
					u.message.Set("安装失败，可切换下载源重试或打开发布页。")
					a.notice(err)
				}
				return
			}
			u.phase.Set(installed)
			u.message.Set("已安装 v" + r.Version + "，下次启动生效。")
			if !a.aboutVisible() {
				a.c.Toast(u.message.Peek())
			}
		})
	}()
}

func (a *App) restartUpdated() {
	if a.updates.phase.Peek() != installed {
		return
	}
	desk := a.studio.Peek()
	if a.writing.Peek() || a.scanning.Peek() || len(a.drafts) != 0 || desk != nil && desk.changed() {
		a.c.Toast("请先保存修改并等待当前任务完成，再重启")
		return
	}
	mygo.App.Relaunch()
}
