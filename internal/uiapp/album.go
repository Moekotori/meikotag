package uiapp

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/organize"
)

func (a *App) albumSearch(w *organizer, panel ui.Element, empty *ui.Signal[bool]) {
	panel.Style(s.Width(810), s.Height(646))
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	term := ui.NewSignal(a.albumTerm(w.ids))
	source, country := choice(a, &a.choices.AlbumSource), choice(a, &a.choices.Region)
	records := ui.NewSignalFunc([]match.Album(nil), nil)
	selected := ui.NewSignal(-1)
	info := ui.NewSignal("输入专辑名、艺术家或社团，搜索时发送关键词和所选地区。")
	cover := ui.NewSignal[*ui.Bitmap](nil)
	withArt := choice(a, &a.choices.AlbumArt)
	busy := ui.NewSignal(false)
	var pic []byte
	var abort context.CancelFunc
	reset := func() {
		if abort != nil {
			abort()
		}
		selected.Set(-1)
		records.Set(nil)
		cover.Set(nil)
		pic = nil
		info.Set("选择来源和发行地区后搜索。")
	}
	search := func() {
		if busy.Peek() {
			return
		}
		reset()
		busy.Set(true)
		info.Set("正在查询专辑…")
		src, q, region := source.Peek(), term.Peek(), country.Peek()
		go func() {
			items, err := a.online.Albums(ctx, src, q, region)
			a.c.Post(func() {
				if ctx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				busy.Set(false)
				if err != nil {
					info.Set(err.Error())
					return
				}
				records.Set(items)
				info.Set(fmt.Sprintf("找到 %d 张专辑，选择发行版本后会加载封面预览。", len(items)))
			})
		}()
	}
	choose := func(i int, album match.Album) {
		if busy.Peek() {
			return
		}
		if abort != nil {
			abort()
		}
		selected.Set(i)
		pic = nil
		cover.Set(nil)
		artCtx, stop := context.WithCancel(ctx)
		abort = stop
		info.Set("正在获取封面…")
		go func() {
			b, err := a.online.AlbumCover(artCtx, album)
			thumb := decodeFor(artCtx, b, 450)
			a.c.Post(func() {
				if artCtx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				if err != nil || thumb == nil {
					info.Set("没有可用封面，仍可配对曲目。")
					return
				}
				pic = b
				cover.Set(thumb)
				info.Set(coverDescription(b, true))
			})
		}()
	}
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		tabStrip([]scopeChoice{{match.ITunes, "iTunes"}, {match.MusicBrainz, "MusicBrainz"}}, source.Get, func(v string) {
			if !busy.Peek() {
				reset()
				source.Set(v)
			}
		}, 108)
		ui.Spacer()
		ui.Show(func() bool { return source.Get() == match.ITunes }, func() {
			tabStrip([]scopeChoice{{"JP", "日本"}, {"CN", "中国"}, {"US", "美国"}, {"TW", "台湾"}, {"GB", "英国"}}, country.Get, func(v string) {
				if !busy.Peek() {
					reset()
					country.Set(v)
				}
			}, 55)
		})
	})
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		input := ui.TextInput(term).OnChange(reset).OnSubmit(search)
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { focusSearch(input, term) })
		input.Label("搜索专辑名").Placeholder("专辑名或艺术家").Style(fieldStyle, grow).Disabled(busy.Get)
		action("search", "搜索专辑", primary, search).Disabled(busy.Get)
	})
	ui.Row().Style(grow, s.Gap(16), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(grow, border, s.Radius(6), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				items := records.Get()
				if len(items) == 0 {
					ui.Text("搜索结果将在这里显示").Style(caption, s.Padding(18))
					return
				}
				list := ui.List(items, func(x match.Album) string { return x.ID }, func(x match.Album, row ui.ListRow) {
					active := func() bool { return selected.Get() == row.Index() }
					ui.Column().Style(s.Height(62), s.Justify(s.Center), s.Padding(0, 14), s.Gap(5), rowline, s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), s.Cursor(s.CursorPointer)).OnClick(func() { choose(ui.Untrack(row.Index), x) }).Children(func() {
						ui.Text(x.Title).Style(subhead, s.When(active, s.TextColor(blue))).Tooltip(x.Title)
						ui.Text(fmt.Sprintf("%s  ·  %s  %s  ·  %d 首", x.Artist, x.Date, x.Country, x.Count)).Style(caption)
					})
				}).RowHeight(62)
				list.Style(grow).Label("专辑候选").Tooltip("Alt+↑ / ↓ 切换专辑")
				candidateKeys(len(items), selected.Peek, func(i int) {
					choose(i, items[i])
					list.ScrollTo(i, 0)
				})
			})
		})
		ui.Column().Style(s.Width(207), s.Gap(11), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(cover.Get, func(b *ui.Bitmap) { albumImage(b, 182, 7) })
			ui.Text(info.Get).Style(caption, s.MaxLines(4), s.LineHeight(1.5))
			ui.Show(busy.Get, func() { ui.Spinner() })
		})
	})
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Checkbox(empty, "只填入空字段")
		ui.Checkbox(withArt, "同时嵌入封面").Disabled(func() bool { return cover.Get() == nil || busy.Get() })
		ui.Spacer()
		action("image", "只取封面", button, func() {
			a.organizer.Set(nil)
			a.preparePlan(planOptions{mode: "专辑封面", ids: w.ids, empty: empty.Peek(), cover: pic})
		}).Disabled(func() bool { return cover.Get() == nil || busy.Get() })
		dialogAction("album", "整专配对", func() {
			i := selected.Peek()
			if i < 0 || i >= len(records.Peek()) {
				return
			}
			album := records.Peek()[i]
			if abort != nil {
				abort()
			}
			busy.Set(true)
			info.Set("正在获取完整曲目表…")
			o := planOptions{mode: albumMode, ids: w.ids, empty: empty.Peek()}
			if withArt.Peek() && cover.Peek() != nil {
				o.cover = pic
			}
			go func() {
				items, err := a.online.AlbumTracks(ctx, album)
				for _, v := range items {
					o.tracks = append(o.tracks, organize.Track{Tags: v.Tags, Millis: v.Millis})
				}
				a.c.Post(func() {
					if ctx.Err() != nil || a.organizer.Peek() != w {
						return
					}
					busy.Set(false)
					if err != nil {
						info.Set(err.Error())
						return
					}
					a.organizer.Set(nil)
					a.preparePlan(o)
				})
			}()
		}, func() bool { return selected.Get() < 0 || busy.Get() })
	})
}
