package uiapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/organize"
)

func (a *App) sourceLyricsDialog(w *organizer, panel ui.Element) {
	if w.sourceLyrics == nil {
		w.sourceLyrics = &sourceLyrics{provider: match.NetEase, filter: "全部", empty: true, all: !a.multi.Peek(), amll: a.amll.Peek()}
	}
	cur := w.sourceLyrics
	panel.Style(s.Width(1070), s.Height(700), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(92)), s.Gap(12), s.Padding(21), s.Radius(13), enter)
	dialogTitle("captions", sourceLyricsMode, func() { a.organizer.Set(nil) })
	provider, input := ui.NewSignal(cur.provider), ui.NewSignal(cur.input)
	table := ui.NewSignal(cur.table)
	kind := ui.NewSignal("album")
	if cur.playlist {
		kind.Set("playlist")
	}
	all, empty, word := ui.NewSignal(cur.all), ui.NewSignal(cur.empty), ui.NewSignal(cur.amll)
	busy, msg, rev := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(0)
	ctx, dispose := context.WithCancel(a.ctx)
	ui.OnCleanup(dispose)
	var stop context.CancelFunc
	start := func(indices []int, load bool) {
		if busy.Peek() {
			return
		}
		c, ok := a.online.(listClient)
		if !ok {
			a.c.Toast("当前来源不提供曲目表")
			return
		}
		v := *w.sourceLyrics
		v.empty, v.amll = empty.Peek(), word.Peek()
		if load {
			v.provider, v.input, v.playlist, v.all = provider.Peek(), input.Peek(), kind.Peek() == "playlist", all.Peek()
			v.table = table.Peek()
			v.filter = "全部"
			v.links = nil
			v.results = nil
		} else {
			v.results = slices.Clone(v.results)
		}
		set := sliceSet(w.ids)
		if v.all {
			set = a.currentSet()
		}
		src := a.fieldSource()
		run, cancel := context.WithCancel(ctx)
		stop = cancel
		busy.Set(true)
		msg.Set("正在读取曲目表…")
		go func() {
			defer cancel()
			var err error
			if load {
				err = v.load(run, c, src, set)
				if err == nil {
					indices = v.filtered("全部")
				}
			}
			var last time.Time
			if err == nil {
				err = v.fetch(run, c, indices, func(note string) {
					if time.Since(last) < 150*time.Millisecond {
						return
					}
					last = time.Now()
					a.c.Post(func() {
						if run.Err() == nil {
							msg.Set(note)
						}
					})
				})
			}
			a.c.Post(func() {
				if ctx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				busy.Set(false)
				if len(v.links) > 0 {
					if load && v.source.Source != "" {
						v.provider, v.playlist = v.source.Source, v.source.Playlist
						provider.Set(v.provider)
						if v.playlist {
							kind.Set("playlist")
						} else {
							kind.Set("album")
						}
					}
					w.sourceLyrics = &v
					rev.Update(inc)
				}
				switch {
				case errors.Is(err, context.Canceled):
					msg.Set("查询已停止，可在「尚未查询」中继续")
				case err != nil:
					msg.Set(err.Error())
				default:
					msg.Set(v.source.Warning)
				}
			})
		}()
	}
	ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		tabStrip([]scopeChoice{{match.NetEase, "网易云音乐"}, {match.QQ, "QQ 音乐"}}, provider.Get, func(k string) {
			if !busy.Peek() {
				provider.Set(k)
			}
		}, 96)
		tabStrip([]scopeChoice{{"album", "专辑"}, {"playlist", "歌单"}}, kind.Get, func(k string) {
			if !busy.Peek() {
				kind.Set(k)
			}
		}, 62)
		ui.Show(func() bool { return table.Get() == "" }, func() {
			ui.TextInput(input).Placeholder("编号或完整链接").Label("专辑或歌单").Style(fieldStyle, grow).Disabled(busy.Get)
		}, func() {
			ui.Text(func() string { return filepath.Base(table.Get()) }).Style(grow, label).Tooltip(table.Get)
			tool("x", "改用编号或链接", func() { table.Set("") }).Disabled(busy.Get)
		})
		dialogAction("search", "配对并查询歌词", func() { start(nil, true) }, func() bool { return busy.Get() || table.Get() == "" && strings.TrimSpace(input.Get()) == "" })
	})
	ui.Row().Style(s.Gap(14), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		action("file-text", "导入曲目表", button, func() {
			if path := a.chooseFile("选择带歌曲编号的曲目表", []string{"csv", "tsv"}); path != "" {
				table.Set(path)
				msg.Set("")
			}
		}).Style(smallStyle).Disabled(busy.Get).Tooltip("CSV / TSV 需有 TITLE 和歌曲 ID，QQ 音乐使用 MID。可加 ARTIST、ALBUM、TRACK、MS（毫秒）")
		ui.Checkbox(all, "使用整个当前列表").Disabled(busy.Get)
		ui.Text(func() string {
			n := len(w.ids)
			if all.Get() {
				n = a.ids.Get().Len()
			}
			return count(n) + " 首"
		}).Style(caption)
		ui.Checkbox(empty, "只填空").Disabled(busy.Get)
		ui.Checkbox(word, "同时查询 AMLL 逐字").Disabled(busy.Get)
		ui.Spacer()
		ui.Show(busy.Get, func() {
			action("circle-stop", "停止", ghost, func() {
				if stop != nil {
					stop()
				}
			}).Style(smallStyle)
		})
	})
	ui.Show(func() bool { return msg.Get() != "" }, func() { ui.Text(msg.Get).Style(caption, s.MaxLines(2)).Tooltip(msg.Get) })
	ui.DynamicOn(rev.Get, func(_ int) {
		v := w.sourceLyrics
		if len(v.links) == 0 {
			ui.Column().Style(grow, s.Background(mist), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Radius(9), s.Padding(23)).Children(func() {
				icon("captions", 30).Style(s.TextColor(blue))
				ui.Text("核对来源列表与本地曲目").Style(subhead)
				ui.Text("按曲名、艺人、时长和专辑轨位一一配对。对未配对或时间不符的歌曲可单独更换来源曲目。").Style(label, s.SingleLine(false), s.MaxLines(3), s.MaxWidth(600))
				ui.Text("使用公开列表，或导入含曲名和歌曲 ID 的 CSV / TSV。QQ 音乐请提供 MID。").Style(caption, s.SingleLine(false), s.MaxLines(2))
				ui.Text("查询只发送来源编号，不上传本地文件。").Style(caption)
			})
			return
		}
		ui.Show(func() bool {
			return v.table != table.Get() || v.provider != provider.Get() || v.playlist != (kind.Get() == "playlist") || strings.TrimSpace(v.input) != strings.TrimSpace(input.Get()) || v.all != all.Get()
		}, func() {
			ui.Text("来源或本地范围已改变，请重新配对并查询歌词。").Style(caption, s.TextColor(amber))
		}, func() {
			v.filterView(a, w, busy, empty, func(indices []int) { start(indices, false) }, func() { rev.Update(inc) })
		})
	})
}

func (v *sourceLyrics) filterView(a *App, w *organizer, busy, empty *ui.Signal[bool], retry func([]int), refresh func()) {
	name := ui.NewSignal(first(v.filter, "全部"))
	missing := v.sourceOnly()
	ui.Row().Style(s.Gap(9), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.Button("").Label("歌词结果筛选").Style(button, s.Gap(7)).Children(func() { ui.Text(name.Get); icon("chevron-down", 14) }).Menu(func(m *ui.Menu) {
			for _, label := range []string{"全部", "仅问题", "完整", "时长冲突", "配对待核对", "未配对", "无结果", "仅原文", "缺翻译", "缺逐字", "来源提醒", "尚未查询"} {
				n := len(v.filtered(label))
				m.Item(fmt.Sprintf("%s · %d", label, n)).Checked(label == name.Peek()).OnClick(func() { v.filter = label; name.Set(label) })
			}
		})
		ui.Text(fmt.Sprintf("%s · %s · 来源 %d 首", v.source.Source, v.source.Name, len(v.source.Tracks))).Style(grow, label).Tooltip(v.source.Name)
		if len(v.skipped) > 0 {
			ui.Text(count(len(v.skipped))+" 首读取失败").Style(caption, s.TextColor(amber)).Tooltip(strings.Join(v.skipped[:min(5, len(v.skipped))], "\n"))
		}
		if len(missing) > 0 {
			action("list-music", "来源未配对 "+count(len(missing)), ghost, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
				m.Item("复制清单").OnClick(func() {
					var lines []string
					for _, i := range missing {
						x := v.source.Tracks[i]
						lines = append(lines, x.Title+" · "+x.Artist)
					}
					a.c.Clipboard().SetText(strings.Join(lines, "\r\n"))
				})
				for _, j := range missing[:min(14, len(missing))] {
					m.Item(v.source.Tracks[j].Title).Disabled(true)
				}
			})
		}
	})
	ui.DynamicOn(name.Get, func(category string) {
		ids := v.filtered(category)
		if len(ids) == 0 {
			ui.Text("此分类没有歌曲").Style(caption)
			return
		}
		if !slices.Contains(ids, v.focus) {
			v.focus = ids[0]
		}
		focus := ui.NewSignal(v.focus)
		ui.Row().Style(grow, border, s.Radius(8), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
			list := ui.List(ids, func(i int) int { return i }, func(i int, row ui.ListRow) {
				file := v.files[i]
				issues := v.issues(i)
				tip := first(strings.Join(issues, " · "), "歌词完整")
				if v.staged[file.ID] {
					tip = "已暂存 · " + tip
				}
				ui.Column().Style(s.Height(61), s.Padding(9, 12), s.Gap(4), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
					ui.Text(file.DisplayTitle()).Style(label).Tooltip(file.Path)
					ui.Text(tip).Style(caption, s.When(len(issues) > 0, s.TextColor(amber))).Tooltip(tip)
				})
			})
			list.RowHeight(61).Select(focus).SelectionColor(tint).Style(s.Width(s.Percent(38)), s.Background(mist)).Label("歌词核对结果")
			ui.Column().Style(grow, s.Gap(9), s.Padding(15)).Children(func() {
				ui.DynamicOn(focus.Get, func(i int) {
					if i < 0 || i >= len(v.links) {
						return
					}
					v.focus = i
					file, l := v.files[i], v.links[i]
					ui.Text(file.DisplayTitle() + " · " + first(file.Artist, "未知艺术家") + " · " + timeCode(file.Millis)).Style(subhead).Tooltip(file.Path)
					if l.Index >= 0 {
						x := v.source.Tracks[l.Index]
						ui.Text("来源 · "+x.Title+" · "+first(x.Artist, "未知艺术家")+" · "+timeCode(x.Millis)).Style(label, s.MaxLines(2))
					}
					ui.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						ui.Text(l.Reason).Style(caption, grow)
						action("arrow-up-down", "更换配对", button, nil).Style(smallStyle).Disabled(busy.Get).Menu(func(m *ui.Menu) {
							v.songMenu(m, i, func(j int) { organize.Assign(v.links, i, j); v.filter = "全部"; refresh() })
						})
						action("refresh-cw", "重查本曲", ghost, func() { retry([]int{i}) }).Style(smallStyle).Disabled(func() bool { return busy.Get() || l.Index < 0 })
					})
					ui.ScrollView().Style(grow, s.Gap(8)).Children(func() {
						if x := v.result(i); x != nil {
							for _, problem := range x.Problems {
								ui.Text(problem).Style(caption, s.TextColor(amber), s.MaxLines(3))
							}
							for _, lane := range [][2]string{{"原文", x.Candidate.Lyrics}, {"翻译", x.Candidate.Translation}, {"逐字", x.Candidate.WordLyrics}, {"罗马音", x.Candidate.Romanization}} {
								preview := first(lane[1], "未返回")
								if len(preview) > 2048 {
									preview = strings.ToValidUTF8(preview[:2048], "") + "…"
								}
								ui.Text(lane[0]).Style(caption, s.NoShrink(true))
								ui.Text(preview).Style(label, s.SingleLine(false), s.MaxLines(4), s.NoShrink(true))
							}
						} else {
							ui.Text("请配对后点「重查本曲」").Style(caption)
						}
					})
				})
			})
		})
		ui.Row().Style(s.Gap(9), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("当前 %d 首 · 时间和配对冲突默认不勾选", len(ids))).Style(caption, grow, s.MaxLines(2))
			action("refresh-cw", "重查当前分类", button, func() { retry(ids) }).Disabled(busy.Get)
			action("list-checks", "预览当前分类", primary, func() { v.empty = empty.Peek(); a.reviewSourceLyrics(w, ids) }).Disabled(busy.Get)
		})
	})
}

func (v *sourceLyrics) songMenu(m *ui.Menu, i int, change func(int)) {
	m.Item("取消配对").OnClick(func() { change(-1) })
	add := func(sub *ui.Menu, from, to int) {
		for j := from; j < to; j++ {
			x := v.source.Tracks[j]
			sub.Item(fmt.Sprintf("%d · %s", j+1, x.Title)).Subtitle(x.Artist + " · " + timeCode(x.Millis)).Checked(v.links[i].Index == j).OnClick(func() { change(j) })
		}
	}
	n := len(v.source.Tracks)
	if n <= 16 {
		add(m, 0, n)
		return
	}
	for lo := 0; lo < n; lo += 16 {
		start, end := lo, min(n, lo+16)
		m.Submenu(fmt.Sprintf("%d – %d", start+1, end), func(sub *ui.Menu) { add(sub, start, end) })
	}
}
