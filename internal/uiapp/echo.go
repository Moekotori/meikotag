package uiapp

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/media"
)

// Both entry points run this off the UI thread. A remembered path is
// only a hint and must still pass the Steam database checks.
func discoverEchoSources(lastPath string) ([]echo.Source, int) {
	found := echo.Discover()
	previous := slices.IndexFunc(found, func(s echo.Source) bool { return echo.SamePath(s.Path, lastPath) })
	if previous < 0 && filepath.IsAbs(lastPath) && echo.IsSteamLibrary(lastPath) {
		previous = len(found)
		found = append(found, echo.Source{Path: lastPath, Name: filepath.Base(filepath.Dir(lastPath)) + " / " + filepath.Base(lastPath)})
	}
	return found, previous
}

func (a *App) echoPicker(panel ui.Element) {
	panel.Style(s.Width(600), s.MaxWidth(600), s.Padding(26), s.Gap(15), s.Radius(18), enter)
	dialogTitle("audio-lines", "ECHO 曲库", func() { a.openEcho.Set(false) })
	ids := a.echoSelection
	ui.OnCleanup(func() { a.echoSelection = nil })
	ui.Text("Steam 版 ECHO · 导入只读，分析结果写回所选曲库").Style(label)
	sources := ui.NewSignalFunc([]echo.Source(nil), nil)
	current := ui.NewSignal(a.echoStart)
	rangeList := ui.NewSignalFunc([]echo.Scope(nil), nil)
	selected := ui.NewSignal("")
	scopeID := func(s echo.Scope) string { return s.Kind + "/" + s.Key }
	names := map[string]string{}
	errText := ui.NewSignal("")
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	lastPath := a.choices.EchoPath
	go func() {
		found, previous := discoverEchoSources(lastPath)
		a.c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			for _, manual := range sources.Peek() {
				if !slices.ContainsFunc(found, func(s echo.Source) bool { return echo.SamePath(s.Path, manual.Path) }) {
					found = append(found, manual)
				}
			}
			sources.Set(found)
			if current.Peek().Path == "" && len(found) > 0 {
				current.Set(found[max(0, previous)])
			}
		})
	}()
	ui.Watch(current.Get, func(src, _ echo.Source) {
		errText.Set("")
		rangeList.Set(nil)
		selected.Set("")
		if src.Path == "" {
			return
		}
		go func() {
			c, e := echo.Open(src)
			var choices []echo.Scope
			if e == nil {
				if len(ids) > 0 {
					choices = []echo.Scope{{Kind: "all", Name: "已选 " + count(len(ids)) + " 首 · 按完整路径匹配"}}
				} else {
					choices, e = c.Scopes(ctx)
				}
				c.Close()
			}
			a.c.Post(func() {
				if ctx.Err() != nil || current.Peek() != src {
					return
				}
				if e != nil {
					errText.Set(e.Error())
					return
				} else if !slices.ContainsFunc(sources.Peek(), func(s echo.Source) bool { return echo.SamePath(s.Path, src.Path) }) {
					sources.Set(append(slices.Clone(sources.Peek()), src))
				}
				clear(names)
				for _, v := range choices {
					names[scopeID(v)] = v.Name
				}
				rangeList.Set(choices)
				if len(choices) > 0 {
					id := scopeID(choices[0])
					if len(ids) == 0 && echo.SamePath(src.Path, a.choices.EchoPath) {
						if _, ok := names[a.choices.EchoScope]; ok {
							id = a.choices.EchoScope
						}
					}
					selected.Set(id)
				}
			})
		}()
	})
	ui.Watch(selected.Get, func(id, _ string) {
		if id == "" || len(ids) > 0 {
			return
		}
		path := current.Peek().Path
		if path != a.choices.EchoPath || id != a.choices.EchoScope {
			a.choices.EchoPath, a.choices.EchoScope = path, id
			a.savePrefsSoon()
		}
	})
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text("曲库").Style(label, s.Width(52))
		ui.Button("").Style(button, grow, s.Height(40)).Label("选择 ECHO 曲库").Children(func() {
			ui.Text(func() string { return first(current.Get().Name, "请选择数据库") }).Style(grow, s.SingleLine(true))
			icon("chevron-down", 15)
		}).Menu(func(m *ui.Menu) {
			for _, src := range sources.Peek() {
				m.Item(src.Name).Subtitle(src.Path).Radio(src == current.Peek()).OnClick(func() { current.Set(src) })
			}
			if len(sources.Peek()) == 0 {
				m.Item("未发现默认曲库，请点浏览").Disabled(true)
			}
		})
		action("folder-open", "浏览", button, func() {
			path := a.chooseFile("选择 Steam 版 ECHO 的 library.sqlite", []string{"sqlite"})
			if path == "" {
				return
			}
			src := echo.Source{Name: filepath.Base(filepath.Dir(path)) + " / " + filepath.Base(path), Path: path}
			current.Set(src)
		})
	})
	ui.Text(func() string { return current.Get().Path }).Style(caption)
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text("范围").Style(label, s.Width(52))
		ui.SelectNamed(selected, func() []string {
			var names []string
			for _, choice := range rangeList.Get() {
				names = append(names, scopeID(choice))
			}
			return names
		}, func(key string) string {
			if name := names[key]; name != "" {
				return name
			}
			return "正在载入…"
		}).Label("曲库范围").Style(grow, s.Height(40))
	})
	ui.Show(func() bool { return errText.Get() != "" }, func() { ui.Text(errText).Style(s.FontSize(13), s.TextColor(danger)) })
	ui.Column().Style(s.Background(soft), s.Radius(10), s.Padding(14), s.Gap(7)).Children(func() {
		if len(ids) > 0 {
			ui.Text("关联歌曲或分析 BPM 和响度").Style(subhead)
			ui.Text("按路径、大小和修改时间匹配。关联后的歌曲会跳过模板重命名。").Style(s.FontSize(13), s.LineHeight(1.55), s.TextColor(body))
			return
		}
		ui.Text("BPM 分析与响度分析").Style(subhead)
		ui.Text("可直接补齐本地歌曲缺失的分析结果，无需先导入。").Style(s.FontSize(13), s.LineHeight(1.55), s.TextColor(body)).
			Tooltip("跳过音游、远程、缺失、隐藏的歌曲和 CUE 分轨")
	})
	disabled := func() bool { return len(rangeList.Get()) == 0 || a.scanning.Get() || a.writing.Get() }
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		action("", "取消", button, func() { a.openEcho.Set(false) })
		action("audio-lines", "分析并回传…", gentle, func() {
			for _, choice := range rangeList.Peek() {
				if scopeID(choice) == selected.Peek() {
					src := current.Peek()
					a.openEcho.Set(false)
					a.confirmAnalysis(src, choice, ids)
					return
				}
			}
		}).Disabled(disabled)
		if len(ids) > 0 {
			action("arrow-right", "关联所选", primary, func() {
				src := current.Peek()
				a.openEcho.Set(false)
				a.linkEchoSelected(src, ids)
			}).Disabled(disabled)
			return
		}
		action("arrow-right", "导入到曲库", primary, func() {
			for _, choice := range rangeList.Peek() {
				if scopeID(choice) == selected.Peek() {
					a.openEcho.Set(false)
					a.importEcho(current.Peek(), choice)
					return
				}
			}
		}).Disabled(disabled)
	})
}
func (a *App) importEcho(src echo.Source, scope echo.Scope) {
	if !a.canWrite() {
		return
	}
	a.scanning.Set(true)
	a.status.Set("正在导入 ECHO 索引…")
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	go func() {
		defer cancel()
		last := time.Time{}
		stats, err := a.db.ImportEcho(ctx, src, scope, func(n int) {
			if time.Since(last) < 200*time.Millisecond {
				return
			}
			last = time.Now()
			a.c.Post(func() { a.status.Set("正在导入 ECHO · " + count(n) + " 首") })
		})
		canceled := ctx.Err() != nil
		a.c.Post(func() {
			a.scanning.Set(false)
			a.status.Set("")
			if stats.Local > 0 {
				a.lastEcho.Set(true)
				a.search.Set("")
				a.clearChecks()
				a.filter.Set("echo")
				a.refresh(0, true)
				if id := a.active.Peek(); id != 0 {
					a.load(id)
				}
			}
			if err != nil {
				if canceled {
					a.c.Toast("已停止导入，已完成的分批结果保留在曲库中")
				} else {
					a.notice(err)
				}
				return
			}
			a.c.AddToast(ui.Toast{Title: "已导入 ECHO · " + count(stats.Local) + " 条本地记录", Description: fmt.Sprintf("跳过 %d 条音游、%d 条远程、%d 条 CUE、%d 条隐藏或缺失、%d 条其他记录", stats.Game, stats.Remote, stats.Cue, stats.Hidden, stats.Unsupported), Timeout: 7 * time.Second})
		})
	}()
}
func (a *App) echoDetail(e *editor) {
	ui.ScrollView().Style(grow, s.Gap(14), s.Padding(19, 23, 24, 23)).Children(func() {
		for _, d := range e.echo {
			ui.Row().Style(s.Gap(7)).Children(func() {
				icon("audio-lines", 20).Style(s.TextColor(blue))
				ui.Text(d.Name).Style(subhead).Tooltip(d.Ref.Source)
				ui.Spacer()
				tool("refresh-cw", "刷新 ECHO 数据", a.refreshEchoDetail)
				tool("table-2", "ECHO 标签表", nil).Menu(a.tableMenu)
				if d.Liked {
					tag("我喜欢", blue, tint)
				}
				if d.Game != "" {
					tag(d.Game, body, hover)
				}
			})
			if d.Warning != "" {
				ui.Text(d.Warning).Style(s.FontSize(13), s.TextColor(danger))
				action("refresh-cw", "重新关联 ECHO 曲库…", gentle, func() {
					a.echoStart = echo.Source{}
					a.echoSelection = []int64{e.record.ID}
					a.openEcho.Set(true)
				})
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(first(d.Tags.First("BPM"), "—")+" BPM   ·   "+first(d.Loudness, "— LUFS")).Style(label, grow, figures)
				action("audio-lines", "分析并回传…", gentle, func() {
					a.confirmAnalysis(echo.Source{Name: d.Name, Path: d.Ref.Source}, echo.Scope{Name: filepath.Base(e.record.Path)}, []int64{e.record.ID})
				}).Style(smallStyle).Disabled(func() bool { return d.Warning != "" || d.Game != "" || e.lyricsOnly || a.scanning.Get() })
			})
			if d.Watch {
				ui.Text("所在目录已开启 ECHO 监听").Style(caption, s.TextColor(green))
			} else {
				ui.Text("保存后可在 ECHO 执行增量扫描").Style(caption)
			}
			if len(d.Playlists) > 0 {
				ui.Text("歌单  "+strings.Join(d.Playlists, " / ")).Style(s.MaxLines(3), s.FontSize(13), s.TextColor(body))
			}
			if len(d.Personal) > 0 {
				ui.Text("个人标签  "+strings.Join(d.Personal, " / ")).Style(s.MaxLines(3), s.FontSize(13), s.TextColor(body))
			}
			if d.CoverPath != "" && !e.lyricsOnly {
				label := "使用 ECHO 缓存封面"
				if d.Game != "" {
					label = "使用游戏背景作封面"
				}
				action("image", label, button, func() {
					a.ask(label+"？", d.CoverPath+"\n将载入当前草稿，可在封面页确认。", "载入", func() { a.readArt(e, d.CoverPath); a.tab.Set("cover") })
				}).Tooltip(d.CoverPath)
			}
			ui.Box().Style(rule)
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text("字段").Style(caption, s.Width(78))
				ui.Text("文件 / 草稿").Style(caption, grow)
				ui.Text("ECHO").Style(caption, grow)
				ui.Box().Style(s.Width(30))
			})
			for _, k := range slices.Sorted(maps.Keys(d.Tags)) {
				text := fieldText(k, d.Tags[k])
				current := fieldText(k, e.values(k))
				ui.Row().Style(s.Gap(6), s.Height(34), s.NoShrink(true)).Children(func() {
					ui.Text(fieldName(k)).Style(label, s.Width(78))
					ui.Text(first(current, "—")).Style(caption, grow).Tooltip(current)
					ui.Text(text).Style(label, grow, s.When(text != current, s.TextColor(blue))).Tooltip(text)
					tool("arrow-left", "使用 ECHO 的"+fieldName(k), func() { a.apply(e, (echo.TableRow{Tags: media.Tags{k: d.Tags[k]}}).Patch(e.track())) }).Disabled(e.lyricsOnly || text == current)
				})
			}
			action("tags", "仅填入空标签", gentle, func() {
				a.fillEchoTags(e, d.Tags)
			}).Disabled(e.lyricsOnly || d.Game != "")
			if len(d.Lyrics) > 0 {
				if d.Document != "" {
					action("file-text", "载入完整 ECHO 歌词文档", button, func() {
						use := func() {
							a.applyLyricTracks(e, media.Tags{"LYRICS": {d.Document}})
							e.lyricKey.Set("LYRICS")
							a.tab.Set("lyrics")
						}
						if e.track().HasLyrics {
							a.ask("用 ECHO 文档替换原文？", "保留逐字信息、和声与角色。保存后原文轨将使用 ECHO JSON 格式。", "载入", use)
						} else {
							use()
						}
					})
				}
				action("mic-vocal", "按轨道载入 ECHO 歌词", button, func() {
					use := func() { a.applyLyricTracks(e, d.Lyrics); e.lyricKey.Set("LYRICS"); a.tab.Set("lyrics") }
					if e.track().HasLyrics {
						a.ask("替换同名歌词？", "只更新当前草稿，保存前可撤销。", "载入", use)
					} else {
						use()
					}
				})
			}
		}
	})
}

func (a *App) fillEchoTags(e *editor, tags media.Tags) {
	track := e.record.Summary
	go func() {
		err := a.db.CheckCompletion(a.ctx, track, nil)
		a.c.Post(func() {
			if a.current.Peek() != e || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			empty := media.Tags{}
			for k, v := range tags {
				if len(e.values(k)) == 0 {
					empty[k] = v
				}
			}
			if len(empty) == 0 {
				a.c.Toast("没有可补全的空标签")
				return
			}
			a.apply(e, (echo.TableRow{Tags: empty}).Patch(e.track()))
		})
	}()
}
