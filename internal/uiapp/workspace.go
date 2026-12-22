package uiapp

import (
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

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

func (a *App) View() {
	a.connect()
	ui.Column().Style(root).Children(func() {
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
	ui.Shortcut(0, ui.KeySpace, a.player.toggle)
	ui.Shortcut(0, ui.KeyF1, func() { a.help.Set(true) })
	ui.DynamicOn(a.studio.Get, func(d *lyricDesk) {
		if d != nil {
			d.view()
			return
		}
		a.libraryKeys()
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

func (a *App) libraryKeys() {
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.openSheet(filtersMode) })
	ui.Shortcut(ui.Cmd, ui.KeyH, func() { a.openSheet(actionsMode) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() { a.openSheet(columnsMode) })
	ui.Shortcut(ui.Cmd, ui.KeyI, func() { a.organize(pasteMode) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, func() { a.organize(albumMode) })
	ui.Shortcut(ui.Cmd, ui.KeyZ, func() { a.draftHistory(false) })
	ui.Shortcut(ui.Cmd, ui.KeyY, func() { a.draftHistory(true) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyL, a.pickLyrics)
	ui.Shortcut(ui.Cmd, ui.KeyO, func() { a.pick(false) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyO, func() { a.pick(true) })
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { focusSearch(a.searchField, a.search) })
	ui.Shortcut(0, ui.KeyEscape, func() {
		switch {
		case a.multi.Peek() || a.selectAll.Peek() || a.checked.PeekLen() > 0:
			a.clearChecks()
		case a.search.Peek() != "" && !a.c.FocusTakesText():
			a.search.Set("")
		case a.work.scope.Peek() != nil && !a.c.FocusTakesText():
			a.clearScope()
		}
	})
	ui.Shortcut(ui.Alt, ui.KeyUp, func() { a.stepTrack(-1) })
	ui.Shortcut(ui.Alt, ui.KeyDown, func() { a.stepTrack(1) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.save)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, a.saveAll)
	ui.Shortcut(ui.Cmd, ui.KeyM, a.matchCurrentTab)
	ui.Shortcut(ui.Cmd, ui.KeyL, func() {
		if a.active.Peek() == 0 {
			a.pickLyrics()
		} else {
			a.openDesk(a.current.Peek())
		}
	})
	ui.Shortcut(0, ui.KeyF5, a.reload)
	ui.Shortcut(ui.Cmd, ui.KeyA, func() {
		if a.ids.Peek().Len() > 0 && !a.querying.Peek() {
			a.toggleAll()
		}
	})
}

func focusSearch(input *ui.TextInputElement, query *ui.Signal[string]) {
	if input != nil && input.Valid() {
		input.Focus()
		input.SetTextSelection(0, utf8.RuneCountInString(query.Peek()))
	}
}

func (a *App) header() {
	bar := a.c.TitleBar()
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(43, b.Height)), s.Padding(0, b.Right+9, 0, b.Left+17))
	}), rowline, a.wallFill(wallTitle, paper), a.wallBorder(), s.Gap(3), s.NoShrink(true)).Children(func() {
		ui.Row().Label(Name).Style(s.Gap(8), s.FontSize(19), s.FontWeight(s.Bold), s.LetterSpacing(-.5), s.NoShrink(true)).Children(func() {
			if mark := decode(Logo(), 52); mark != nil {
				ui.Image(mark).Style(s.Width(24), s.Height(24))
			}
			ui.Text(Name)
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
		})
	})
	ui.Show(func() bool { return a.studio.Get() == nil && a.counts.Get().All > 0 }, func() {
		vline(18).Style(s.Margin(0, 10, 0, 16))
		action("folder-plus", "添加文件夹", ghost, func() { a.pick(true) }).Style(s.Height(31)).Tooltip("添加文件夹  ·  Ctrl+Shift+O")
		action("file-plus-2", "添加文件", ghost, func() { a.pick(false) }).Style(s.Height(31)).Tooltip("添加文件  ·  Ctrl+O")
		action("captions", "打开歌词", ghost, a.pickLyrics).Style(s.Height(31)).Tooltip("独立打开歌词  ·  Ctrl+Shift+L")
		action("album", "整理与导出", ghost, nil).Style(s.Height(31)).Menu(a.organizeMenu)
	})
	ui.Spacer()
	ui.Show(func() bool { return a.updates.release.Get() != nil }, func() {
		tool("arrow-up", "查看版本更新", a.showAbout).Style(s.TextColor(blue), s.Background(tint))
	})
	ui.Show(func() bool { return a.studio.Get() == nil }, func() {
		action("", "使用指南", ghost, nil).Style(smallStyle, s.TextColor(muted), s.FontSize(13)).Menu(a.guideMenu).Tooltip("常用操作与快捷键")
	}, func() {
		tool("keyboard", "快捷键  ·  F1", func() { a.help.Set(true) })
	})
	tool("settings", "偏好设置", a.openSettings)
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
		ui.Show(func() bool { return a.loading.Get() || len(a.args) > 0 && (a.scanning.Get() || a.querying.Get()) }, func() { ui.Spinner() }, func() {
			ui.Column().Style(s.Width(s.Percent(75)), s.MaxWidth(860), s.MinWidth(780), s.Gap(36),
				s.When(func() bool { return a.c.Size().Get().Height < 710 }, s.Gap(19))).Children(func() {
				a.startPanel()
				ui.Show(a.echoVisible, func() {
					sources := ui.NewSignalFunc([]echo.Source(nil), nil)
					go func() {
						found := echo.Discover()
						a.c.Post(func() {
							if a.counts.Peek().All == 0 && !a.hideEcho.Peek() {
								sources.Set(found)
							}
						})
					}()
					ui.Column().Style(s.Gap(4)).Children(func() {
						ui.Row().Style(s.Height(39), rowline).Children(func() {
							ui.Text("ECHO 曲库").Style(subhead, s.FontSize(17))
							ui.Spacer()
							action("folder-open", "选择曲库文件", ghost, func() { a.openEchoFrom(echo.Source{}) }).Style(smallStyle, s.TextColor(muted))
						})
						ui.Dynamic(func() {
							found := sources.Get()
							if len(found) == 0 {
								ui.Text("未找到本机曲库，可以手动选择 ECHO 数据库文件。").Style(caption, s.Padding(13, 0))
								return
							}
							for _, src := range found[:min(len(found), 2)] {
								ui.Button("").Label(src.Name).OnClick(func() { a.openEchoFrom(src) }).Style(ghost, s.Height(61), s.Padding(0, 10), s.Gap(16), s.Justify(s.Start)).Children(func() {
									icon("audio-lines", 24).Style(s.TextColor(blue))
									ui.Column().Style(grow, s.Gap(3)).Children(func() {
										ui.Text(src.Name).Style(subhead, s.FontSize(16))
										ui.Text("本机  ·  "+filepath.Base(src.Path)).Style(caption, s.FontSize(12)).Tooltip(src.Path)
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
	})
}

type navItem struct{ id, icon, text string }

var navs = []navItem{
	{"all", "list-music", "全部曲目"}, {"dirty", "pen-line", "未保存"},
	{"tags", "tags", "标签不全"}, {"lyrics", "mic-vocal", "缺少歌词"}, {"cover", "image", "缺少封面"}, {"lost", "folder-input", "文件缺失"},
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
			return s.Px(58)
		}
		return s.Px(min(216, max(172, w*.131)))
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
				icon(item.icon, 17)
				ui.Show(func() bool { return !compact() }, func() {
					ui.Text(item.text).Style(s.SingleLine(true), grow)
					if counter {
						ui.Text(func() string {
							n := a.navCount(item.id)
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
			show := func() { nav(item, true, func() { a.clearScope(); a.filter.Set(item.id) }) }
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
		nav(navItem{"edit", "list-checks", "批量编辑"}, false, func() {
			if ui.Untrack(a.numChecked) == 0 {
				a.multi.Set(true)
				return
			}
			a.batchEdit()
		}).Disabled(func() bool { return a.ids.Get().Len() == 0 || a.querying.Get() })
		nav(navItem{"save", "save-all", "保存全部"}, false, a.saveAll).Disabled(func() bool { return a.dirty.Len() == 0 || a.writing.Get() || a.scanning.Get() }).Tooltip("保存全部草稿  ·  Ctrl+Shift+S")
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
