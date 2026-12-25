package uiapp

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/update"
)

// Set at link time for the Workshop executable. Both editions share user
// preferences, so the distribution channel must never be saved there.
var updateChannel = "github"

const workshopUpdateNotice = "此版本由 Steam 创意工坊更新。请保持订阅，更新前先退出 MeikoTag。"

type updatePhase uint8

const (
	updateIdle updatePhase = iota
	checking
	installing
	installed
)

type updatePanel struct {
	workshop                        bool
	source, mirror                  *ui.Signal[string]
	open, auto, autoInstall         *ui.Signal[bool]
	phase                           *ui.Signal[updatePhase]
	release                         *ui.Signal[*update.Release]
	message                         *ui.Signal[string]
	progress                        *ui.Signal[int]
	cancel                          context.CancelFunc
	checked, background, closeAfter bool
}

func newUpdatePanel(pref func(string) string) *updatePanel {
	id := pref("updateSource")
	if id != update.ProxyCom && id != update.ProxyOrg && id != update.Custom {
		id = update.Direct
	}
	notice := "仅获取 GitHub 正式版，安装前会校验并备份程序。"
	if !update.CanInstall {
		notice = "检测到新版本后，可用浏览器下载对应平台的软件包，退出后手动替换。"
	}
	return &updatePanel{
		workshop: updateChannel == "workshop",
		source:   ui.NewSignal(id), mirror: ui.NewSignal(pref("updateMirror")),
		open: ui.NewSignal(false), auto: ui.NewSignal(pref("autoUpdate") != "false"),
		autoInstall: ui.NewSignal(update.CanInstall && pref("autoInstall") != "false"),
		phase:       ui.NewSignal(updateIdle), release: ui.NewSignal[*update.Release](nil),
		message: ui.NewSignal(notice), progress: ui.NewSignal(0),
	}
}

func (a *App) autoUpdateChanged() {
	a.savePrefs()
	u := a.updates
	if u.auto.Peek() {
		a.checkUpdate(true)
	} else if u.background && (u.phase.Peek() == checking || u.phase.Peek() == installing) {
		u.cancel()
	}
}

func (a *App) autoInstallChanged() {
	a.savePrefs()
	u := a.updates
	if !u.autoInstall.Peek() {
		if u.background && u.phase.Peek() == installing {
			u.cancel()
		}
		return
	}
	if u.auto.Peek() && u.release.Peek() != nil {
		a.startUpdate(true)
	}
}

func (a *App) autoInstallChoice() {
	if !update.CanInstall {
		return
	}
	u := a.updates
	ui.Checkbox(u.autoInstall, "自动下载并安装，下次启动生效").OnChange(a.autoInstallChanged).
		Disabled(func() bool { return !u.auto.Get() }).
		Tooltip("启动检查发现新版本后，在后台校验并替换程序。保留上一版，不会自动重启。")
}

func (a *App) checkUpdate(background bool) {
	u := a.updates
	if u.workshop || u.phase.Peek() != updateIdle {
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
				u.message.Set("")
				if update.CanInstall && background && u.auto.Peek() && u.autoInstall.Peek() {
					a.startUpdate(true)
				} else if background && !a.aboutVisible() {
					a.updateToast("MeikoTag v"+r.Version+" 已发布", "查看本次改进和下载选项")
				}
			}
		})
	}()
}

func (a *App) installUpdate() {
	a.startUpdate(false)
}

func (a *App) startUpdate(background bool) {
	u := a.updates
	r := u.release.Peek()
	if !update.CanInstall || u.workshop || r == nil || u.phase.Peek() != updateIdle || background && (!u.auto.Peek() || !u.autoInstall.Peek()) {
		return
	}
	source := update.Source{ID: u.source.Peek(), Prefix: u.mirror.Peek()}
	if !source.Valid() {
		u.message.Set("发现新版本，请先检查下载源的镜像前缀。")
		if background && !a.aboutVisible() {
			a.updateToast("自动更新未开始", "请检查下载源的镜像前缀")
		}
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	u.cancel, u.background = cancel, background
	u.progress.Set(0)
	u.phase.Set(installing)
	u.message.Set("")
	go func() {
		defer cancel()
		err := r.Install(ctx, source, func(percent int) {
			a.c.Post(func() {
				u.progress.Set(percent)
			})
		})
		a.c.Post(func() {
			if a.ctx.Err() != nil {
				return
			}
			if u.closeAfter && a.win != nil {
				u.closeAfter = false
				defer a.win.Close()
			}
			if err != nil {
				u.phase.Set(updateIdle)
				if errors.Is(err, context.Canceled) {
					u.message.Set("已取消更新")
				} else {
					u.message.Set("安装失败，可切换下载源重试或打开发布页。")
					if background && !a.aboutVisible() {
						a.updateToast("自动更新未完成", "可切换下载源后重试")
					} else {
						a.notice(err)
					}
				}
				return
			}
			u.phase.Set(installed)
			if !a.aboutVisible() {
				a.updateToast("MeikoTag v"+r.Version+" 已就绪", "下次启动生效，可以继续编辑")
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
