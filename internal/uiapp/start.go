package uiapp

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

func (a *App) startPanel() {
	small := func() bool { return a.c.Size().Get().Height < 715 || a.c.Size().Get().Width < 1080 }
	ui.Row().Style(s.Gap(62), s.When(small, s.Gap(42))).Children(func() {
		ui.DynamicOn(small, func(short bool) {
			size := float32(243)
			if short {
				size = 205
			}
			a.welcomeRecord(size)
		})
		ui.Column().Style(grow, s.Gap(9), s.When(small, s.Gap(6))).Children(func() {
			ui.Row().Style(s.Gap(7)).Children(func() {
				ui.Text("打开音乐").Style(title, s.FontSize(32), s.When(small, s.FontSize(27)))
				icon("cheer", 23).Style(s.TextColor(rgb(0xff91b1)), s.Y(-8))
			})
			ui.Text("把歌曲、文件夹或歌词文件拖到这里").Style(caption, s.FontSize(14), s.Margin(0, 0, 10, 0), s.When(small, s.Margin(0, 0, 4, 0)))
			for i, item := range []struct {
				icon, title, hint, key string
				color                  s.Color
				run                    func()
			}{
				{"music-notes", "选择音乐文件", "可一次选择多首", keyText("Ctrl + O"), onAccent, func() { a.pick(false) }},
				{"folder-plus", "添加文件夹", "包含子文件夹", keyText("Ctrl + Shift + O"), pair("#b96a13", "#ffca79"), func() { a.pick(true) }},
				{"captions", "打开歌词", "单独编辑歌词", keyText("Ctrl + Shift + L"), pair("#9951ad", "#e1a3f9"), a.pickLyrics},
			} {
				look := s.Of(button, s.BorderColor(line), s.TextColor(ink), s.Hover(s.BorderColor(blue)))
				hint := muted
				if i == 0 {
					look = s.Of(primary, s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: cobalt.Alpha(.16)}))
					hint = onAccent
				}
				ui.Button("").Label(item.title).Tooltip(item.key).OnClick(item.run).Style(look, s.Radius(15), s.Height(52), s.Padding(0, 16, 0, 10), s.Gap(12), s.Justify(s.Start), s.When(small, s.Height(44))).Children(func() {
					welcomeIcon(item.icon, item.color, 32)
					ui.Text(item.title).Style(s.FontSize(15), s.FontWeight(s.Semibold))
					ui.Spacer()
					ui.Text(func() string {
						if a.advanced() {
							return item.key
						}
						return item.hint
					}).Style(caption, figures, s.FontSize(12), s.TextColor(hint))
					icon("chevron-right", 16).Style(s.TextColor(hint))
				})
			}
			ui.Show(a.showTips, a.practiceInvite)
		})
	})
}

func welcomeIcon(name string, color s.Color, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size*.35), s.Background(color.Alpha(.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		icon(name, size*.56).Style(s.TextColor(color))
	})
}

func (a *App) welcomeEcho() {
	sources := ui.NewSignalFunc([]echo.Source(nil), nil)
	checking := ui.NewSignal(false)
	disposed := false
	ui.OnCleanup(func() { disposed = true })
	var lastPath string
	refresh := func() {
		if checking.Peek() || len(sources.Peek()) > 0 && lastPath == a.choices.EchoPath {
			return
		}
		checking.Set(true)
		lastPath = a.choices.EchoPath
		go func(path string) {
			found, previous := discoverEchoSources(path)
			// Preserve the active library and keep a remembered choice visible.
			if previous >= 2 {
				found[1] = found[previous]
			}
			a.c.Post(func() {
				if disposed || a.hideEcho.Peek() || a.counts.Peek().All != 0 {
					return
				}
				sources.Set(found[:min(len(found), 2)])
				checking.Set(false)
			})
		}(lastPath)
	}
	refresh()
	// Retry empty results when switching back from ECHO, without polling.
	active := a.c.WindowActive()
	ui.Watch(func() bool { return active.Get() && !a.openEcho.Get() && !a.inSettings() }, func(visible, _ bool) {
		if visible {
			refresh()
		}
	})
	ui.Row().Style(s.Gap(15), s.MinHeight(72), s.Padding(12, 16), s.Radius(20), border, a.wallFill(wallPanel, paper)).Children(func() {
		welcomeIcon("audio-lines", blue, 40)
		ui.Column().Style(s.Gap(3)).Children(func() {
			ui.Text("ECHO 曲库").Style(subhead, s.FontSize(16))
			ui.Text("头像 · BPM · 响度").Style(caption, s.FontSize(12))
		})
		vline(27)
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				found := sources.Get()
				if len(found) == 0 {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							if checking.Get() {
								return "正在查找本机曲库…"
							}
							return "未找到本机曲库，请手动选择曲库文件。"
						}).Style(caption, grow, s.SingleLine(false), s.MaxLines(2))
						a.portraitAction(echo.Source{}).Style(s.Height(34), s.Radius(10), s.NoShrink(true))
					})
					return
				}
				for _, src := range found {
					ui.Row().Style(s.Gap(6)).Children(func() {
						ui.Button("").Label(src.Name).Tooltip(src.Path).OnClick(func() { a.openEchoFrom(src) }).
							Style(ghost, grow, s.Height(46), s.Radius(12), s.Gap(10)).Children(func() {
							ui.Column().Style(grow, s.Gap(2)).Children(func() {
								ui.Text(src.Name).Style(subhead)
								ui.Text("本机  ·  "+filepath.Base(src.Path)).Style(caption, s.FontSize(12))
							})
							ui.Text("选择范围").Style(s.TextColor(blue), s.SingleLine(true))
							icon("chevron-right", 16).Style(s.TextColor(blue))
						})
						a.portraitAction(src).Style(s.Height(34), s.Radius(10), s.NoShrink(true))
					})
				}
			})
		})
		ui.Column().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
			action("audio-lines", "分析 ECHO 全库", gentle, a.analyzeWholeEcho).Style(s.Radius(10), s.Height(34)).
				Disabled(a.echoBusy).Tooltip(wholeEchoTip)
			action("folder-open", "选择曲库文件", ghost, func() { a.openEchoFrom(echo.Source{}) }).Style(s.Radius(10), s.Height(30))
		})
	})
}
