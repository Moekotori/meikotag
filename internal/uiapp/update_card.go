package uiapp

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/update"
)

func (a *App) updateToast(title, description string) {
	a.c.AddToast(ui.Toast{
		ID: "version-update", Title: title, Description: description,
		Action: "查看更新", OnAction: a.showAbout, Timeout: 8 * time.Second,
	})
}

func (u *updatePanel) downloadStatus() string {
	if u.progress.Get() >= 100 {
		return "校验并安装中"
	}
	return "下载中 " + strconv.Itoa(u.progress.Get()) + "%"
}

func (a *App) updateBadge() {
	u := a.updates
	if u.workshop {
		return
	}
	ui.DynamicOn(u.release.Get, func(r *update.Release) {
		if r == nil {
			return
		}
		ui.DynamicOn(u.phase.Get, func(phase updatePhase) {
			glyph, color := "twinkle", blue
			switch phase {
			case installing:
				glyph = "cloud-download"
			case installed:
				glyph, color = "check-check", green
			}
			ui.Button("").Label("查看版本更新").Tooltip("查看版本更新 · v"+r.Version).OnClick(a.showAbout).
				Style(gentle, smallStyle, s.Radius(15), s.TextColor(color), s.Background(color.Alpha(.10)), s.Margin(0, 5)).Children(func() {
				icon(glyph, 15)
				ui.Show(func() bool {
					bar := a.c.TitleBar().Get()
					return a.c.Size().Get().Width-bar.Left-bar.Right >= 1020
				}, func() {
					ui.Text(func() string {
						switch phase {
						case installing:
							return u.downloadStatus()
						case installed:
							return "更新已就绪"
						default:
							return "新版 v" + r.Version
						}
					}).Style(figures, s.MaxWidth(118))
				})
			})
		})
	})
}

func (a *App) updateCard(open func(string)) {
	u := a.updates
	ui.DynamicOn(u.release.Get, func(r *update.Release) {
		ui.DynamicOn(u.phase.Get, func(phase updatePhase) {
			glyph, heading, color := "refresh-cw", "版本更新", blue
			switch {
			case phase == installed:
				glyph, heading, color = "check-check", "更新已就绪", green
			case phase == installing:
				glyph, heading = "cloud-download", "正在更新"
			case r != nil:
				glyph, heading = "twinkle", "发现新版本"
			}
			ui.Column().Style(s.Radius(12), s.Padding(16), s.Gap(12), s.NoShrink(true),
				ui.GradientFill(ui.LinearGradient{Angle: 120, From: color.Alpha(.12), To: color.Alpha(.035)})).
				Children(func() {
					ui.Row().Style(s.Gap(11)).Children(func() {
						ui.Box().Style(s.Width(38), s.Height(38), s.Radius(12), s.Background(paper),
							s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							if phase == checking {
								ui.Spinner()
							} else {
								icon(glyph, 21).Style(s.TextColor(color))
							}
						})
						ui.Column().Style(grow, s.Gap(3)).Children(func() {
							ui.Text(heading).Style(subhead, s.FontSize(16))
							if r != nil {
								version := "v" + r.Version
								if r.Size() > 0 {
									version += "   ·   " + bytesLabel(r.Size())
								}
								ui.Text(version).Style(caption, figures, s.TextColor(color))
							}
						})
						a.updateAction(phase, r, open)
					})
					if phase == installing {
						ui.ProgressBar(func() float64 {
							return float64(u.progress.Get()) / 100
						}).Style(s.Height(5), s.TextColor(color))
					}
					if r != nil {
						for _, item := range r.Highlights {
							ui.Row().Style(s.Gap(9)).Children(func() {
								dot(color, 5)
								ui.Text(item).Style(grow, s.TextColor(body), s.FontSize(13), s.LineHeight(1.45), s.MaxLines(2))
							})
						}
					}
					a.updateFooter(phase, r, open)
				})
		})
	})
}

func (a *App) updateAction(phase updatePhase, r *update.Release, open func(string)) {
	u := a.updates
	switch {
	case phase == checking || phase == installing:
		action("", "取消", button, func() { u.cancel() })
	case phase == installed:
		action("refresh-cw", "立即重启", primary, a.restartUpdated)
	case r == nil:
		action("refresh-cw", "检查更新", button, func() { a.checkUpdate(false) })
	case !update.CanInstall:
		action("download", "浏览器下载", primary, func() { open(r.PackageURL()) })
	default:
		action("download", "下载并安装", primary, a.installUpdate).Disabled(func() bool {
			return u.source.Get() == update.Custom && !validMirror(u.mirror.Get())
		})
	}
}

func (a *App) updateFooter(phase updatePhase, r *update.Release, open func(string)) {
	u := a.updates
	ui.Row().Style(s.Gap(6)).Children(func() {
		ui.Text(func() string {
			switch phase {
			case installing:
				return u.downloadStatus()
			case installed:
				return "下次启动生效，可以继续编辑。"
			default:
				if r != nil && u.message.Get() == "" {
					if !update.CanInstall {
						return "下载后请退出程序，手动更新。"
					}
					return "安装前会校验更新包并备份当前版本。"
				}
				return u.message.Get()
			}
		}).Style(grow, s.FontSize(12.5), s.TextColor(muted), s.LineHeight(1.45))
		action("arrow-up", "发布页", ghost, func() {
			if r != nil {
				open(r.Page())
			} else {
				open(update.Releases)
			}
		}).Style(smallStyle, s.TextColor(blue))
	})
}
