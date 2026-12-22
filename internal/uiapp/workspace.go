package uiapp

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

func (a *App) View() {
	a.connect()
	ui.Column().Style(root).OnFileDrop(a.importPaths).OnFileDragOver(a.dragging.Set).Children(func() {
		a.header()
		ui.DynamicOn(a.studio.Get, func(d *lyricDesk) {
			if d != nil {
				d.view()
				return
			}
			a.libraryKeys()
			ui.Show(func() bool { return a.counts.Get().All == 0 }, a.welcome, func() {
				ui.Row().Style(grow, s.Align(s.Stretch)).Children(func() {
					ui.Column().Style(grow).Children(func() {
						ui.Row().Style(grow, s.Align(s.Stretch)).Children(func() { a.navigation(); a.catalog() })
						a.listenBar()
					})
					a.inspector()
				})
			})
		})
		a.operation()
		ui.Show(a.dragging, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(10), s.Bottom(10), s.Left(10), s.Right(10), s.Background(soft.Alpha(.95)), s.Radius(7), s.BorderWidth(2), s.BorderColor(blue), s.Align(s.Center), s.Justify(s.Center), s.Gap(18)).Children(func() {
				icon("folder-input", 44).Style(s.TextColor(blue))
				ui.Show(func() bool { return a.studio.Get() != nil }, func() {
					ui.Text("松开以导入歌词").Style(title)
					ui.Text("支持原文、翻译和罗马音文件").Style(label)
				}, func() {
					ui.Text("松开以添加文件").Style(title)
					ui.Text("也可以将歌词或封面拖给当前歌曲").Style(label)
				})
			})
		})
	})
	a.dialogs()
	ui.Shortcut(0, ui.KeySpace, a.player.toggle)
	ui.Shortcut(0, ui.KeyF1, func() { a.help.Set(true) })
}
func (a *App) libraryKeys() {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyL, a.pickLyrics)
	ui.Shortcut(ui.Cmd, ui.KeyO, func() { a.pick(false) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, func() { a.pick(true) })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if a.searchField.Valid() {
			a.searchField.Focus()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyS, a.save)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, a.saveAll)
	ui.Shortcut(ui.Cmd, ui.KeyM, a.matchCurrentTab)
	ui.Shortcut(ui.Cmd, ui.KeyL, func() {
		if a.current.Peek() == nil {
			a.pickLyrics()
		} else {
			a.openDesk(a.current.Peek())
		}
	})
	ui.Shortcut(0, ui.KeyF5, a.reload)
	ui.Shortcut(ui.Cmd, ui.KeyA, func() {
		if a.ids.Peek().Len() > 0 {
			a.toggleAll()
		}
	})
}

func (a *App) header() {
	bar := a.c.TitleBar()
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(43, b.Height)), s.Padding(0, b.Right+9, 0, b.Left+17))
	}), rowline, s.Gap(3), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Gap(0), s.FontSize(23), s.LetterSpacing(-.4), s.NoShrink(true)).Children(func() {
			ui.Text("meiko").Style(s.FontWeight(s.Bold))
			ui.Text("tag").Style(s.FontWeight(s.Medium), s.TextColor(blue))
		})
		ui.Text("·   v0.1.0").Style(caption, s.Margin(4, 0, 0, 7), s.FontSize(12))
		ui.Spacer()
		ui.Show(func() bool { return a.studio.Get() == nil }, func() {
			tool("file-plus-2", "添加文件  ·  Ctrl+O", func() { a.pick(false) })
			tool("folder-plus", "添加文件夹  ·  Ctrl+Shift+O", func() { a.pick(true) })
			tool("captions", "独立打开歌词  ·  Ctrl+Shift+L", a.pickLyrics)
		})
		tool("keyboard", "快捷键  ·  F1", func() { a.help.Set(true) })
		tool("settings", "偏好设置", func() { a.settings.Set(true) })
		ui.Show(func() bool { return bar.Get().Right > 0 }, func() { vline(16).Style(s.Margin(0, 4, 0, 6)) })
	})
}
func (a *App) openEchoFrom(src echo.Source) {
	a.echoStart = src
	a.openEcho.Set(true)
}
func (a *App) welcome() {
	ui.Column().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 25, 32, 25)).Children(func() {
		ui.Show(func() bool { return a.loading.Get() || len(a.args) > 0 && (a.scanning.Get() || a.querying.Get()) }, func() { ui.Spinner() }, func() {
			sources := ui.NewSignalFunc([]echo.Source(nil), nil)
			go func() {
				found := echo.Discover()
				a.c.Post(func() {
					if a.counts.Peek().All == 0 {
						sources.Set(found)
					}
				})
			}()
			ui.Column().Style(s.Width(s.Percent(72)), s.MaxWidth(880), s.MinWidth(720), s.Gap(36)).Children(func() {
				ui.Row().Style(s.Gap(44)).Children(func() {
					ui.DynamicOn(func() bool { return a.c.Size().Get().Height > 850 }, func(tall bool) {
						size := float32(211)
						if tall {
							size = 286
						}
						albumImage(sleeve(), size, 1).Style(s.Shadow(s.BoxShadow{Y: 6, Blur: 19, Color: s.Hex("#1a1b2f22")}))
					})
					ui.Column().Style(grow, s.Gap(10)).Children(func() {
						ui.Text("添加音乐").Style(title, s.FontSize(38), s.LetterSpacing(-.8))
						ui.Text("拖入歌曲或文件夹，编辑标签、歌词和封面。").Style(label, s.FontSize(16))
						ui.Row().Style(s.Gap(10), s.Margin(15, 0, 5, 0)).Children(func() {
							action("folder-plus", "添加文件夹", primary, func() { a.pick(true) }).Style(s.Height(40), s.Padding(0, 19), s.FontSize(15), s.Radius(22))
							action("file-plus-2", "选择文件", ghost, func() { a.pick(false) }).Style(s.Height(40), s.Padding(0, 18), s.Background(soft), s.FontSize(15), s.Radius(22))
							action("captions", "打开歌词", ghost, a.pickLyrics).Style(s.TextColor(blue), s.Height(38), s.FontSize(14))
						})
						ui.Text("FLAC   ·   MP3   ·   WAV   ·   M4A   ·   DSF   ·   DFF   ·   TAK   ·   …").Style(caption, s.FontSize(12))
					})
				})
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Row().Style(s.Height(39), rowline).Children(func() {
						ui.Text("ECHO 曲库").Style(subhead, s.FontSize(19))
						ui.Spacer()
						action("folder-open", "打开其他曲库", ghost, func() { a.openEchoFrom(echo.Source{}) }).Style(smallStyle, s.TextColor(muted))
					})
					ui.Dynamic(func() {
						found := sources.Get()
						if len(found) == 0 {
							action("audio-lines", "从 ECHO 曲库导入", ghost, func() { a.openEchoFrom(echo.Source{}) }).Style(s.Justify(s.Start), s.Height(55), s.FontSize(15))
							return
						}
						for _, src := range found[:min(len(found), 2)] {
							ui.Button("").Label(src.Name).OnClick(func() { a.openEchoFrom(src) }).Style(ghost, s.Height(61), s.Padding(0, 10), s.Gap(16), s.Justify(s.Start)).Children(func() {
								icon("audio-lines", 24).Style(s.TextColor(blue))
								ui.Column().Style(grow, s.Gap(3)).Children(func() {
									ui.Text(src.Name).Style(subhead, s.FontSize(16))
									ui.Text(src.Path).Style(caption).Tooltip(src.Path)
								})
								ui.Text("选择范围").Style(label, s.TextColor(muted))
								icon("chevron-right", 16)
							})
						}
					})
				})
			})
		})
	})
}

type navItem struct{ id, icon, text string }

var navs = []navItem{
	{"all", "music-2", "曲目"}, {"dirty", "pen-line", "未保存"},
	{"tags", "tags", "标签不全"}, {"lyrics", "mic-vocal", "缺少歌词"}, {"cover", "image", "缺少封面"},
}

func (a *App) navCount(id string) int {
	c := a.counts.Get()
	switch id {
	case "all":
		return c.All
	case "dirty":
		return a.dirty.Len()
	case "lyrics":
		return c.Lyrics
	case "cover":
		return c.Cover
	default:
		return c.Missing
	}
}
func (a *App) navigation() {
	compact := func() bool { return a.c.Size().Get().Width < 1210 }
	ui.Column().Style(s.Width(func() s.Length {
		w := a.c.Size().Get().Width
		if w < 1210 {
			return s.Px(58)
		}
		return s.Px(min(228, max(166, w*.131)))
	}), s.NoShrink(true), s.Background(mist), s.Padding(16, 8, 10, 8), s.Gap(1)).Children(func() {
		head := func(text string) {
			ui.Show(func() bool { return !compact() }, func() {
				ui.Text(text).Style(caption, s.FontSize(12), s.Margin(13, 12, 6, 12))
			}, func() { ui.Box().Style(rule, s.Margin(10, 7, 9, 7)) })
		}
		nav := func(item navItem, counter bool, fn func()) {
			active := func() bool { return a.filter.Get() == item.id }
			ui.Button("").Label(item.text).Tooltip(item.text).OnClick(fn).
				Style(ghost, s.Justify(s.Start), s.Padding(0, 11), s.Gap(13), s.Height(40), s.NoShrink(true), s.FontSize(15), s.FontWeight(s.Regular), s.TextColor(body),
					s.When(active, s.TextColor(blue), s.FontWeight(s.Medium)),
					s.Hover(s.Background(hover)), s.When(compact, s.Justify(s.Center), s.Padding(0))).Children(func() {
				icon(item.icon, 18)
				ui.Show(func() bool { return !compact() }, func() {
					ui.Text(item.text).Style(s.SingleLine(true), grow)
					if counter {
						ui.Text(func() string {
							v := count(a.navCount(item.id))
							if a.snapshots.Get() && item.id != "all" && item.id != "dirty" {
								return "≈ " + v
							}
							return v
						}).Style(caption, s.NoShrink(true), s.FontSize(12), s.When(active, s.TextColor(blue)))
					}
				})
			})
		}
		for i, item := range navs {
			if i == 0 {
				head("资料库")
			}
			if i == 2 {
				head("待整理")
			}
			nav(item, true, func() { a.search.Set(""); a.filter.Set(item.id) })
		}
		head("来源")
		nav(navItem{"connect", "audio-lines", "ECHO 曲库"}, false, func() { a.openEchoFrom(echo.Source{}) })
		ui.Show(a.lastEcho, func() {
			nav(navItem{"echo", "history", "上次导入"}, false, func() { a.search.Set(""); a.filter.Set("echo") })
		})
		ui.Spacer()
		ui.Box().Style(rule, s.Margin(0, 9, 5, 9))
		nav(navItem{"edit", "sliders-horizontal", "批量编辑"}, false, a.batchEdit)
		nav(navItem{"save", "save-all", "保存全部"}, false, a.saveAll)
	})
}

func (a *App) operation() {
	ui.Show(func() bool { return a.status.Get() != "" }, func() {
		ui.Row().Style(before, s.NoShrink(true), s.Height(33), s.Gap(10), s.Padding(0, 16), s.Background(mist)).Children(func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
			ui.Text(a.status).Style(caption, grow)
			action("circle-stop", "停止", ghost, func() {
				if a.scanning.Peek() && a.scanCancel != nil {
					a.scanCancel()
				} else if a.jobCancel != nil {
					a.jobCancel()
				}
			}).Style(smallStyle, s.Height(26))
		})
	})
}

func byline(artist, album string) string {
	if strings.TrimSpace(album) == "" {
		return first(artist, "未知艺术家")
	}
	return first(artist, "未知艺术家") + "  ·  " + album
}
