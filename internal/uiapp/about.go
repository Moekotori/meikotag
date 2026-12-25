package uiapp

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/update"
)

func (a *App) showAbout() {
	a.updates.open.Set(true)
}

func (a *App) aboutVisible() bool {
	return a.updates.open.Peek() || a.page.Peek() == aboutPage
}

func (a *App) aboutDialog(panel ui.Element) {
	panel.Style(s.Width(496), s.MaxHeight(s.Percent(94)), s.Padding(23), s.Gap(19), s.Radius(13), enter)
	a.aboutContent(true)
}

func (a *App) aboutContent(dialog bool) {
	u := a.updates
	open := func(url string) { a.notice(mygo.Shell.OpenExternal(url)) }
	ui.Row().Style(s.Gap(14)).Children(func() {
		if mark := decode(Logo(), 112); mark != nil {
			ui.Image(mark).Style(s.Width(54), s.Height(54))
		}
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Text("关于 MeikoTag").Style(title)
				tag("v"+Version, blue, tint)
			})
			ui.Text("本地音乐标签与歌词编辑器").Style(label)
		})
		if dialog {
			tool("x", "关闭", func() { u.open.Set(false) })
		}
	})
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Text("作者").Style(caption)
		ui.Text("Moekotori").Style(subhead)
		ui.Spacer()
		action("arrow-up", "GitHub 项目", ghost, func() { open(update.Project) }).Style(smallStyle, s.TextColor(blue))
	})
	ui.Box().Style(rule)
	ui.Column().Style(s.Gap(10)).Children(func() {
		if u.workshop {
			ui.Text("版本更新").Style(subhead)
			ui.Text(workshopUpdateNotice).Style(label, s.FontSize(13), s.TextColor(muted))
			return
		}
		ui.Row().Style(s.Gap(9)).Children(func() {
			ui.Text("版本更新").Style(subhead)
			ui.Spacer()
			action("", "发布页", ghost, func() {
				if r := u.release.Peek(); r != nil {
					open(r.Page())
					return
				}
				open(update.Releases)
			}).Style(smallStyle, s.TextColor(blue))
		})
		ui.Text(u.message).Style(label, s.FontSize(13), s.TextColor(muted))
		a.downloadSource()
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Checkbox(u.auto, "启动时自动检查更新").OnChange(a.autoUpdateChanged)
			ui.Spacer()
			ui.Dynamic(func() {
				switch u.phase.Get() {
				case checking, installing:
					ui.Spinner()
					action("", "取消", button, func() { u.cancel() })
				case installed:
					action("refresh-cw", "立即重启", primary, a.restartUpdated)
				default:
					if r := u.release.Get(); r != nil {
						if !update.CanInstall {
							action("download", "浏览器下载", primary, func() { open(r.PackageURL()) })
							return
						}
						action("download", "下载并安装", primary, a.installUpdate).Disabled(func() bool {
							return u.source.Get() == update.Custom && !validMirror(u.mirror.Get())
						})
					} else {
						action("refresh-cw", "检查更新", button, func() { a.checkUpdate(false) })
					}
				}
			})
		})
		a.autoInstallChoice()
	})
	ui.Show(a.echoVisible, func() {
		ui.Column().Style(s.Background(soft), s.Radius(9), s.Padding(15), s.Gap(9)).Children(func() {
			ui.Row().Style(s.Gap(9)).Children(func() {
				icon("audio-lines", 21).Style(s.TextColor(blue))
				ui.Text("ECHO 音乐播放器").Style(subhead)
				ui.Spacer()
				action("arrow-right", "在 Steam 查看", gentle, func() { open("https://store.steampowered.com/app/5105090/") }).Style(smallStyle)
			})
			ui.Text("可从 Steam 版 ECHO 导入曲库或歌单，核对标签、封面和歌词。经确认后可向曲库回传 BPM、响度和真峰值。").Style(s.FontSize(13), s.TextColor(body), s.LineHeight(1.55))
		})
	})
}

func validMirror(prefix string) bool {
	return (update.Source{ID: update.Custom, Prefix: prefix}).Valid()
}

func (a *App) downloadSource() {
	if !update.CanInstall {
		return
	}
	u := a.updates
	busy := func() bool { return u.phase.Get() == installing }
	ui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Text("更新下载源").Style(label)
			ui.Spacer()
			ui.SelectNamed(u.source, []string{update.Direct, update.ProxyCom, update.ProxyOrg, update.Custom}, func(id string) string {
				switch id {
				case update.Direct:
					return "GitHub 直连"
				case update.Custom:
					return "自定义镜像"
				default:
					return "镜像 · " + id
				}
			}).OnChange(a.savePrefs).Label("选择更新下载源").Style(s.Width(232), s.Height(33)).Disabled(busy)
		})
		ui.Show(func() bool { return u.source.Get() == update.Custom }, func() {
			ui.TextInput(u.mirror).Placeholder("https://mirror.example.com/").OnChange(a.savePrefsSoon).
				Label("镜像前缀").Style(fieldStyle, s.Height(33)).Disabled(busy)
		})
		ui.Show(func() bool { return u.source.Get() != update.Direct }, func() {
			invalid := func() bool { return u.source.Get() == update.Custom && !validMirror(u.mirror.Get()) }
			ui.Text(func() string {
				if invalid() {
					return "请输入 HTTPS 前缀，不含账号、参数或文件链接。"
				}
				return "镜像仅下载更新包，版本与校验值由 GitHub 官方提供。"
			}).Style(caption, s.When(invalid, s.TextColor(amber)))
		})
	})
}
