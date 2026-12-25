package uiapp

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

type appPage uint8

const (
	workspacePage appPage = iota
	settingsPage
	appearancePage
	aboutPage
)

func (a *App) inSettings() bool { return a.page.Get() != workspacePage }
func (a *App) advanced() bool   { return a.mode.Get() == advancedMode }

func (a *App) View() {
	a.connect()
	ui.Themed(func() *ui.Theme { return a.appearance.frame.Get().theme }).Style(root).Children(func() {
		a.background(false)
		a.header()
		// Keep the editor and its scroll position, but suspend its shortcuts
		// and drop targets while the settings page owns the workspace.
		ui.Column().Style(grow).Hidden(a.inSettings).AccessHidden(a.inSettings).IgnoreInput(a.inSettings).
			OnFileDrop(a.importPaths).OnFileDragOver(a.dragging.Set).Children(a.workspace)
		ui.Show(a.inSettings, a.settingsPage)
		a.operation()
	})
	a.dialogs()
}

func (a *App) workspace() {
	ui.DynamicOn(a.studio.Get, func(d *lyricDesk) {
		a.bindKeys(a.workspaceKeys(d))
		if d != nil {
			d.view()
			return
		}
		ui.Show(func() bool { return a.counts.Get().All == 0 }, a.welcome, func() {
			shown := a.displayedTrack()
			ui.Row().Style(grow, s.Align(s.Stretch)).Children(func() {
				ui.Column().Style(grow).Children(func() {
					ui.Row().Style(grow, s.Align(s.Stretch)).Children(func() { a.navigation(); a.catalog() })
					a.listenBar(shown)
				})
				a.inspector(shown)
			})
		})
	})
	ui.Show(a.dragging, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(12), s.Bottom(12), s.Left(12), s.Right(12), s.Background(paper.Alpha(.96)), s.Radius(11), s.BorderWidth(2), s.BorderColor(blue), s.Align(s.Center), s.Justify(s.Center), s.Gap(16), feedback).Children(func() {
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
}

// A local read usually completes within a frame or two. Briefly retain
// the previous layout while loading, but never its focus or actions.
// Empty results and failed reads always replace the old view immediately.
func (a *App) displayedTrack() *ui.Signal[*editor] {
	shown := ui.NewSignal(a.current.Peek())
	type state struct {
		track   *editor
		waiting bool
	}
	ui.Watch(func() state {
		return state{a.current.Get(), a.active.Get() != 0 && a.failure.Get() == ""}
	}, func(next, _ state) {
		if next.track == nil && next.waiting && shown.Peek() != nil {
			ui.OnCleanup(a.c.After(90*time.Millisecond, func() { shown.Set(nil) }))
			return
		}
		shown.Set(next.track)
	})
	return shown
}

func (a *App) header() {
	bar := a.c.TitleBar()
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(43, b.Height)), s.Padding(0, b.Right+9, 0, b.Left+17))
	}), rowline, a.wallFill(wallTitle, paper), a.wallBorder(), s.Gap(3), s.NoShrink(true)).Children(func() {
		ui.Row().Label(Name).Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Margin(2, 0, 0, 0)).Children(func() {
				ui.Icon(glyph("wordmark-meiko")).Style(s.Width(62), s.Height(24), s.TextColor(ink))
				ui.Icon(glyph("wordmark-tag")).Style(s.Width(39), s.Height(24), s.TextColor(blue))
			})
			mark := versionWordmark()
			w, h := mark.Size()
			ui.Show(func() bool {
				b := bar.Get()
				return a.c.Size().Get().Width-b.Left-b.Right >= max(900, 840+w)
			}, func() {
				if mark == nil {
					ui.Text("v"+Version).Style(s.SingleLine(true), s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(blue))
					return
				}
				ui.Icon(mark).Label("v"+Version).Style(s.Width(w), s.Height(h), s.TextColor(blue))
			})
		})
		ui.Show(a.inSettings, func() {
			ui.Spacer()
			action("", "完成", primary, a.finishSettings).Style(smallStyle, s.Padding(0, 16))
		}, a.workspaceActions)
		ui.Show(func() bool { return bar.Get().Right > 0 }, func() { vline(16).Style(s.Margin(0, 4, 0, 6)) })
	})
}

func (a *App) workspaceActions() {
	ui.Show(func() bool { return a.studio.Get() != nil }, func() {
		ui.Row().Style(s.Gap(10), s.Margin(1, 0, 0, 10), feedback).Children(func() {
			vline(14)
			ui.Text("歌词编辑").Style(caption)
			a.studioHint()
		})
	})
	ui.Show(func() bool { return a.studio.Get() == nil && a.counts.Get().All > 0 }, func() {
		vline(18).Style(s.Margin(0, 10, 0, 16))
		action("file-plus-2", "添加文件", ghost, func() { a.pick(false) }).Style(s.Height(31)).Tooltip(keyText("添加文件  ·  Ctrl+O"))
		action("folder-plus", "添加文件夹", ghost, func() { a.pick(true) }).Style(s.Height(31)).Tooltip(keyText("添加文件夹  ·  Ctrl+Shift+O"))
		ui.Show(func() bool {
			b := a.c.TitleBar().Get()
			return a.advanced() && a.c.Size().Get().Width-b.Left-b.Right < 900
		}, func() {
			tool("captions", "打开歌词", a.pickLyrics).Tooltip(keyText("独立打开歌词  ·  Ctrl+Shift+L"))
		}, func() {
			action("captions", "打开歌词", ghost, a.pickLyrics).Style(s.Height(31)).Tooltip(keyText("独立打开歌词  ·  Ctrl+Shift+L"))
		})
		ui.Show(a.advanced, func() {
			action("album", "整理与导出", ghost, nil).Style(s.Height(31)).Menu(a.organizeMenu)
		})
	})
	ui.Spacer()
	ui.Show(func() bool { return a.updates.release.Get() != nil }, func() {
		tool("arrow-up", "查看版本更新", a.showAbout).Style(s.TextColor(blue), s.Background(tint))
	})
	ui.Show(func() bool { return a.studio.Get() == nil }, func() {
		modes := ui.Segmented(a.mode, "简单", "进阶")
		modes.Label("编辑模式").Style(s.Height(31), s.Margin(0, 6))
		for i, tip := range []string{"编辑曲名、艺术家、专辑、歌词和封面", "显示更多标签、组合筛选和整理工具"} {
			modes.Choice(i).Tooltip(tip).Style(s.Width(53), s.Padding(0, 6), s.Cursor(s.CursorPointer),
				s.FontSize(13), s.TextColor(muted), s.Checked(s.TextColor(blue), s.FontWeight(s.Semibold)), wash)
		}
		action("", "使用指南", ghost, nil).Style(smallStyle, s.TextColor(muted), s.FontSize(13)).Menu(a.guideMenu).Tooltip("常用操作与快捷键")
	}, func() {
		tool("keyboard", "快捷键  ·  F1", func() { a.help.Set(true) })
	})
	tool("settings", "偏好设置", a.openSettings).Tooltip(keyText("偏好设置  ·  Ctrl+,"))
}

func (a *App) openEchoFrom(src echo.Source) {
	if a.hideEcho.Peek() {
		return
	}
	a.echoSelection = nil
	a.echoStart = src
	a.openEcho.Set(true)
}
func (a *App) welcome() {
	ui.Column().Style(grow, a.wallFill(wallPage, paper), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 25, 32, 25)).Children(func() {
		ui.Show(func() bool { return a.loading.Get() || len(a.args) > 0 && (a.scanning.Get() || a.querying.Get()) }, a.openingView, func() {
			ui.Show(func() bool {
				return a.appearance.preset.Get().id == "classic" && !a.appearance.wall.active() && !a.c.Preferences().HighContrast
			}, func() {
				ui.Box().IgnoreInput(true).Style(fullLayer, ui.GradientFill(ui.LinearGradient{
					Angle: 132, From: s.Hex("#ff7fbf10"), To: s.Hex("#66adff19"),
				}))
			})
			ui.Column().Style(s.Width(s.Percent(75)), s.MaxWidth(880), s.MinWidth(780), s.Gap(44),
				s.When(func() bool { return a.c.Size().Get().Height < 710 }, s.Gap(19))).Children(func() {
				a.startPanel()
				ui.Show(a.echoVisible, a.welcomeEcho)
			})
		})
	})
}

type navItem struct{ id, icon, text string }

var navs = []navItem{
	{"all", "list-music", "全部曲目"}, {"dirty", "pen-line", "未保存"},
	{"tags", "tags", "标签不全"}, {"lyrics", "mic-vocal", "缺少歌词"}, {"cover", "image", "缺少封面"}, {"lost", "folder-input", "文件缺失"},
}

func (a *App) navCount(id string) int {
	if id == "dirty" || id == "save" {
		a.epoch.Get()
		return a.dirty.Len() - len(a.hiddenDrafts)
	}
	c := a.counts.Get()
	switch id {
	case "all":
		return c.All
	case "lyrics":
		return c.Lyrics
	case "cover":
		return c.Cover
	case "lost":
		return c.Lost
	default:
		return c.Missing
	}
}
func (a *App) navigation() {
	compact := func() bool { return a.c.Size().Get().Width < 1160 }
	ui.Column().Style(s.Width(func() s.Length {
		w := a.c.Size().Get().Width
		if w < 1160 {
			return s.Px(78)
		}
		return s.Px(min(216, max(184, w*.131)))
	}), s.NoShrink(true), a.wallFill(wallSidebar, mist), s.Padding(9, 9, 10, 9), s.Gap(3)).Children(func() {
		separate := func() {
			ui.Box().Style(rule, s.Margin(10, 10, 9, 10))
		}
		nav := func(item navItem, counter bool, fn func()) ui.Element {
			active := func() bool { return a.filter.Get() == item.id }
			return ui.Button("").Label(item.text).Tooltip(item.text).OnClick(fn).
				Style(ghost, s.Justify(s.Start), s.Padding(0, 11), s.Gap(10), s.Height(38), s.Radius(5), s.NoShrink(true), s.FontSize(14), s.FontWeight(s.Regular), s.TextColor(body),
					s.Hover(s.Background(hover)), a.rowFill(active, navTint, cobalt.Alpha(.18)), s.When(active, s.TextColor(blue), s.FontWeight(s.Semibold)),
					s.When(compact, s.Justify(s.Center), s.Padding(0))).Children(func() {
				selectionMark(active, 9)
				ui.Show(compact, func() {
					switch item.id {
					case "save", "dirty":
						name := item.text
						if item.id == "save" {
							name = "保存全部"
						}
						ui.Column().Style(s.Gap(1), s.Align(s.Center)).Children(func() {
							ui.Text(name).Style(s.FontSize(12), s.NoWrap(true))
							ui.Text(func() string { return count(a.navCount(item.id)) }).Style(figures, s.FontSize(11), s.NoWrap(true))
						})
					case "edit":
						ui.Text(item.text).Style(s.FontSize(12), s.NoWrap(true))
					default:
						icon(item.icon, 17)
					}
				}, func() {
					icon(item.icon, 17)
					ui.Text(item.text).Style(s.SingleLine(true), grow)
					if counter {
						ui.Text(func() string {
							n := a.navCount(item.id)
							if item.id == "save" || item.id == "dirty" {
								return count(n)
							}
							estimate := a.snapshots.Get() && item.id != "all" && item.id != "dirty" && item.id != "lost"
							if !estimate && (n == 0 || active() && a.search.Get() == "") {
								return ""
							}
							if estimate {
								return "≈ " + count(n)
							}
							return count(n)
						}).Style(caption, figures, s.NoShrink(true), s.FontSize(12), s.When(active, s.TextColor(blue)), wash)
					}
				})
			})
		}
		for i, item := range navs {
			if i == 2 {
				separate()
			}
			show := func() {
				nav(item, true, func() { a.selectFilter(item.id) })
			}
			if item.id == "lost" {
				ui.Show(func() bool { return a.counts.Get().Lost > 0 || a.filter.Get() == "lost" }, show)
			} else {
				show()
			}
		}
		ui.Show(a.echoVisible, func() {
			separate()
			nav(navItem{"connect", "audio-lines", "ECHO 曲库"}, false, func() { a.openEchoFrom(echo.Source{}) })
			ui.Show(a.lastEcho, func() {
				nav(navItem{"echo", "history", "上次导入"}, false, func() { a.filter.Set("echo") })
			})
		})
		ui.Spacer()
		ui.Box().Style(rule, s.Margin(0, 9, 5, 9))
		ui.DynamicOn(func() bool { return a.numChecked() > 0 }, func(checked bool) {
			name := "选择歌曲"
			if checked {
				name = "批量编辑"
			}
			nav(navItem{"edit", "list-checks", name}, false, a.beginBatchEdit).Tooltip(name + keyText("  ·  Ctrl+B")).Disabled(func() bool { return a.ids.Get().Len() == 0 || a.querying.Get() })
		})
		nav(navItem{"save", "save-all", "保存全部草稿"}, true, a.saveAll).Disabled(func() bool { return a.navCount("save") == 0 || a.writing.Get() || a.scanning.Get() }).
			Tooltip(func() string {
				return "保存全部草稿（" + count(a.navCount("save")) + keyText("）  ·  Ctrl+Shift+S")
			})
	})
}

func (a *App) operation() {
	ui.Show(func() bool { return a.status.Get() != "" }, func() {
		ui.Row().Style(before, s.NoShrink(true), s.Height(33), s.Gap(10), s.Padding(0, 16), a.wallFill(wallPlayer, mist), a.wallBorder(), feedback).Children(func() {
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
