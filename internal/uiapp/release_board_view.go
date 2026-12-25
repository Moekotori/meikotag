package uiapp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
)

func (a *App) releasesDialog(w *organizer, panel ui.Element) {
	if w.board == nil {
		w.board = &releaseBoard{empty: true, selected: a.multi.Peek() && ui.Untrack(a.numChecked) > 0, source: match.MusicBrainz, region: first(a.choices.Region, "JP")}
	}
	panel.Style(s.Width(1090), s.Height(720), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(92)), s.Padding(21), s.Gap(12), s.Radius(13), enter)
	dialogTitle("album", releasesMode, func() { a.organizer.Set(nil) })
	root, selected, empty := ui.NewSignal(w.board.root), ui.NewSignal(w.board.selected), ui.NewSignal(w.board.empty)
	source, token := ui.NewSignal(w.board.source), ui.NewSignal("")
	busy, rev, msg := ui.NewSignal(false), ui.NewSignal(0), ui.NewSignal("")
	ctx, dispose := context.WithCancel(a.ctx)
	ui.OnCleanup(dispose)
	var stop context.CancelFunc
	start := func(index int, query string, chosen match.Album) {
		if busy.Peek() {
			return
		}
		b := *w.board
		b.source = source.Peek()
		b.groups = slices.Clone(b.groups)
		if index < 0 {
			b.root, b.selected, b.empty = root.Peek(), selected.Peek(), empty.Peek()
			b.focus = 0
		}
		if index >= 0 {
			b.focus = index
		}
		set := a.currentSet()
		if b.selected {
			set = a.selectedSet()
		}
		src := a.fieldSource()
		run, cancel := context.WithCancel(match.WithDiscogsToken(ctx, token.Peek()))
		stop = cancel
		busy.Set(true)
		msg.Set("正在核对曲目…")
		client := a.online
		go func() {
			defer cancel()
			var last time.Time
			update := func(s string) {
				if time.Since(last) < 130*time.Millisecond {
					return
				}
				last = time.Now()
				a.c.Post(func() {
					if run.Err() == nil {
						msg.Set(s)
					}
				})
			}
			var err error
			if index < 0 {
				err = b.load(run, src, set, client, update)
			} else {
				err = b.retry(run, client, index, query, chosen)
			}
			a.c.Post(func() {
				if ctx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				busy.Set(false)
				msg.Set("")
				if err == nil || errors.Is(err, context.Canceled) && index < 0 && len(b.groups) > 0 {
					w.board = &b
					rev.Update(inc)
				}
				if errors.Is(err, context.Canceled) {
					msg.Set("查询已停止，可单组重试")
				} else if err != nil {
					msg.Set(err.Error())
				}
			})
		}()
	}
	ui.Row().Style(s.Gap(9), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		action("folder-open", "选择目录", button, func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择已入库的音乐目录", Directory: true, DefaultPath: root.Peek()})
			if err != nil {
				a.notice(err)
			} else if len(paths) > 0 {
				root.Set(paths[0])
				selected.Set(false)
			}
		}).Disabled(busy.Get)
		ui.Text(func() string { return first(root.Get(), "当前列表 · "+count(a.ids.Get().Len())+" 首") }).Style(grow, caption).Tooltip(root.Get)
		ui.Show(func() bool { return root.Get() != "" }, func() { tool("x", "恢复当前列表", func() { root.Set("") }).Disabled(busy.Get) })
		ui.Checkbox(selected, "仅已勾选").Disabled(func() bool { return root.Get() != "" || busy.Get() || a.numChecked() == 0 })
		ui.Checkbox(empty, "只填空").Disabled(busy.Get).Tooltip("应用于本次分组查询。调整后请重新查询")
		action("search", "分组并查询", primary, func() { start(-1, "", match.Album{}) }).Disabled(busy.Get)
	})
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text("无 ID 时").Style(caption)
		tabStrip([]scopeChoice{{match.MusicBrainz, "MusicBrainz"}, {match.ITunes, "iTunes"}, {match.Discogs, "Discogs"}}, source.Get, func(v string) {
			if !busy.Peek() {
				source.Set(v)
			}
		}, 99)
		ui.TextInput(token).Password(true).Placeholder("Discogs 个人令牌 · 仅本次查询使用").Label("校对 Discogs 令牌").Style(fieldStyle, grow).Disabled(busy.Get)
	})
	ui.Show(func() bool { return busy.Get() || msg.Get() != "" }, func() {
		ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Text(msg.Get).Style(caption, grow).Tooltip(msg.Get)
			ui.Show(busy.Get, func() {
				action("circle-stop", "停止查询", ghost, func() {
					if stop != nil {
						stop()
					}
				}).Style(smallStyle)
			})
		})
	})
	ui.DynamicOn(rev.Get, func(_ int) {
		b := w.board
		if len(b.groups) == 0 {
			ui.Column().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Background(mist), s.Radius(9), s.Padding(24)).Children(func() {
				icon("album", 30).Style(s.TextColor(blue))
				ui.Text("按发行核对目录里的专辑").Style(subhead)
				ui.Text("在已入库的目录和子目录中归组。已有 MusicBrainz 或 Discogs 发行 ID 时直接查询，其他组用专辑与艺人搜索候选。").Style(label, s.SingleLine(false), s.MaxWidth(600), s.MaxLines(4))
				ui.Text("仅提交发行编号或检索词。文件与草稿仍保存在本机。").Style(caption)
			})
			return
		}
		changed := func() bool { return root.Get() != b.root || selected.Get() != b.selected || empty.Get() != b.empty }
		ui.Show(changed, func() {
			ui.Text("范围或填空设置已调整，请重新分组后预览。").Style(caption, s.TextColor(amber))
		})
		b.releaseResults(a, w, busy, start, changed)
	})
}

func (b *releaseBoard) releaseResults(a *App, w *organizer, busy *ui.Signal[bool], start func(int, string, match.Album), changed func() bool) {
	focus, update := ui.NewSignal(b.focus), ui.NewSignal(0)
	ids := make([]int, len(b.groups))
	for i := range ids {
		ids[i] = i
	}
	ui.Row().Style(grow, border, s.Radius(9), s.Overflow(s.Clip), s.Align(s.Stretch)).Children(func() {
		list := ui.List(ids, func(i int) int { return i }, func(i int, row ui.ListRow) {
			v := &b.groups[i]
			ui.Row().Style(s.Height(67), s.Padding(8, 11), s.Gap(8), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
				on := ui.NewSignal(v.checked)
				ui.Watch(func() bool { update.Get(); return v.checked }, func(x, _ bool) { on.Set(x) })
				ui.Checkbox(on, "").Label("校对 " + v.group.Title).OnChange(func() { v.checked = on.Peek(); update.Update(inc) }).Disabled(func() bool { return busy.Get() || !v.ready() })
				ui.Column().Style(grow, s.Gap(5)).Children(func() {
					ui.Text(fmt.Sprintf("%s · %d 首", v.group.Title, len(v.group.Files))).Style(label).Tooltip(v.group.Folder)
					ui.Text(v.label()).Style(caption, s.When(v.failure != "", s.TextColor(amber))).Tooltip(v.label())
				})
			})
		})
		list.RowHeight(67).Select(focus).SelectionColor(tint).Style(s.Width(s.Percent(39)), s.Background(mist)).Label("发行分组")
		ui.Column().Style(grow, s.Padding(14), s.Gap(9)).Children(func() {
			ui.DynamicOn(focus.Get, func(i int) {
				if i < 0 || i >= len(b.groups) {
					return
				}
				b.focus = i
				v := &b.groups[i]
				q := ui.NewSignal(v.query)
				ui.Text(v.group.Title).Style(subhead).Tooltip(v.group.Folder)
				ui.Text(v.group.Folder).Style(caption).Tooltip(v.group.Folder)
				ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
					ui.TextInput(q).Label("发行检索词").Style(fieldStyle, grow).Disabled(busy.Get)
					action("search", "查候选", button, func() { start(i, q.Peek(), match.Album{}) }).Style(smallStyle).Disabled(busy.Get)
					action("refresh-cw", "重试本组", ghost, func() { start(i, q.Peek(), v.chosen) }).Style(smallStyle).Disabled(busy.Get)
				})
				ui.Text(v.label()).Style(label, s.MaxLines(3), s.When(v.failure != "", s.TextColor(amber))).Tooltip(v.label())
				if v.chosen.ID != "" {
					name := v.chosen.Source + " · " + v.chosen.ID
					if v.chosen.Title != "" {
						name += " · " + v.chosen.Title
					}
					ui.Text(name).Style(caption).Tooltip(name)
				}
				ui.ScrollView().Style(grow, s.Gap(6)).Children(func() {
					for _, s1 := range v.diff.Details {
						ui.Text(s1).Style(caption, s.MaxLines(2), s.NoShrink(true)).Tooltip(s1)
					}
					for _, item := range v.options {
						name := strings.TrimSpace(item.Artist + " · " + item.Title)
						meta := fmt.Sprintf("%s · %s · %s · %s · %d 首", item.Date, item.Country, item.Catalog, item.ID, item.Count)
						ui.Button("").Label("核对此发行 "+item.ID).Style(ghost, s.Height(56), s.NoShrink(true), rowline, s.Padding(6, 9), s.When(item.ID == v.chosen.ID, s.Background(tint))).Disabled(busy.Get).OnClick(func() { start(i, q.Peek(), item) }).Children(func() {
							ui.Column().Style(grow, s.Gap(3)).Children(func() { ui.Text(name).Style(label).Tooltip(name); ui.Text(meta).Style(caption).Tooltip(meta) })
							icon("chevron-right", 15)
						})
					}
				})
				action("table-2", "核对本组差异", gentle, func() { a.reviewReleases(w, i) }).Disabled(func() bool { return !v.ready() || busy.Get() || changed() })
			})
		})
	})
	ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			update.Get()
			n := 0
			for _, v := range b.groups {
				if v.checked {
					n++
				}
			}
			mode := "只填空"
			if !b.empty {
				mode = "允许覆盖"
			}
			return fmt.Sprintf("已选 %d / %d 组 · %s · 每批最多 2,000 首", n, len(b.groups), mode)
		}).Style(caption, grow, s.MaxLines(2))
		if len(b.skipped) > 0 {
			ui.Text(count(len(b.skipped))+" 项未读取").Style(caption, s.TextColor(amber)).Tooltip(strings.Join(b.skipped[:min(6, len(b.skipped))], "\n"))
		}
		selectAllBox("全选可用发行", func() (int, int) {
			update.Get()
			if busy.Get() || changed() {
				return 0, 0
			}
			selected, total := 0, 0
			for i := range b.groups {
				v := &b.groups[i]
				if v.ready() && v.staged == 0 {
					total++
					if v.checked {
						selected++
					}
				}
			}
			return selected, total
		}, func(on bool) {
			for i := range b.groups {
				v := &b.groups[i]
				if v.ready() && v.staged == 0 {
					v.checked = on
				}
			}
			update.Update(inc)
		}).Tooltip("选择已取得曲目表且尚未暂存的发行，预览时仍需核对配对")
		action("", "取消全选", ghost, func() {
			for i := range b.groups {
				b.groups[i].checked = false
			}
			update.Update(inc)
		}).Disabled(busy.Get)
		action("check-check", "预览勾选发行", primary, func() { a.reviewReleases(w, -1) }).Disabled(func() bool {
			update.Get()
			return busy.Get() || changed() || !slices.ContainsFunc(b.groups, func(v releaseReview) bool { return v.checked && v.ready() })
		})
	})
}
