package uiapp

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func (a *App) collectionDetail(v *collectionView, item organize.Finding) {
	r := v.report
	compact := func() bool { return a.c.Size().Get().Height < 715 }
	ui.Show(func() bool { return !compact() }, func() { ui.Text(item.Kind).Style(subhead, s.TextColor(blue)) })
	ui.Text(item.Note).Style(label, s.MaxLines(3), s.SingleLine(false)).Tooltip(item.Note)
	if v.opts.mode == healthMode || len(item.Members) < 2 {
		list := ui.List(item.Members, func(i int) int { return i }, func(i int, row ui.ListRow) {
			song := r.songs[i]
			ui.Button("").Label("定位 "+song.DisplayTitle()).Style(ghost, rowline, s.Height(48), s.Gap(8)).OnClick(func() {
				a.organizer.Set(nil)
				a.openResult(song.ID)
			}).Children(func() {
				ui.Column().Style(grow, s.Gap(2)).Children(func() {
					ui.Text(song.DisplayTitle()).Style(label)
					ui.Text(filepath.Base(song.Path)).Style(caption).Tooltip(song.Path)
				})
				icon("chevron-right", 14)
			})
		})
		list.RowHeight(48).Style(grow).Label("关联曲目")
		if len(item.Members) > 1 {
			action("list-filter", "选中这张专辑", gentle, func() { a.collectionScope(v, []int{r.rows[item.Kind][v.focus]}) })
		}
		return
	}
	reverse := ui.NewSignal(false)
	// The comparison owns a separate position, with the same single opener
	// as the main transport. Switching files stays at the current timestamp.
	player := newPlayback(a)
	player.openSlot = a.player.openSlot
	ui.OnCleanup(player.reset)
	active := ui.NewSignal("")
	ui.DynamicOn(reverse.Get, func(swap bool) {
		dst, src := item.Members[0], item.Members[1]
		if swap || v.opts.mode == localPrintMode {
			dst, src = src, dst
		}
		ui.ScrollView().Style(grow, s.Gap(9), s.When(compact, s.Gap(4))).Children(func() {
			for i, n := range []int{src, dst} {
				song := r.songs[n]
				ui.Column().Style(s.Background(mist), s.Padding(11), s.Radius(7), s.Gap(5), s.NoShrink(true), s.When(compact, s.Padding(3, 8), s.Gap(1))).Children(func() {
					ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
						name := []string{"来源", "目标"}[i]
						if v.opts.mode == localPrintMode {
							name = []string{"参考", "相似"}[i]
						}
						tag(name, blue, tint)
						ui.Text(filepath.Base(song.Path)).Style(subhead, grow).Tooltip(song.Path)
						ui.DynamicOn(func() bool { return active.Get() == song.Path && (player.playing.Get() || player.busy.Get()) }, func(on bool) {
							ico := "play-solid"
							if on {
								ico = "pause-solid"
							}
							tool(ico, "试听"+name, func() {
								if active.Peek() != song.Path {
									pos := player.position()
									a.player.reset()
									player.reset()
									player.comparison = &editor{record: media.Record{Summary: song.Summary}}
									player.seek(pos)
									active.Set(song.Path)
								}
								player.toggle()
							}).Style(s.Height(22), s.Width(25))
						})
					})
					ui.Show(func() bool { return !compact() }, func() {
						album := ""
						if v.opts.mode != localPrintMode {
							album = "  ·  " + first(song.Album, "未知专辑")
						}
						ui.Text(song.DisplayTitle() + "  ·  " + first(song.Artist, "未知艺术家") + album).Style(label)
					})
					facts := []string{song.Format, timeCode(song.Millis), bytesLabel(song.Size)}
					if song.Rate > 0 {
						facts = append(facts, fmt.Sprintf("%g kHz", float64(song.Rate)/1000))
					}
					if song.Bits > 0 {
						facts = append(facts, fmt.Sprintf("%d bit", song.Bits))
					}
					if song.Kbps > 0 {
						facts = append(facts, fmt.Sprintf("%d kbps", song.Kbps))
					}
					ui.Text(strings.Join(facts, "  ·  ")).Style(caption).Tooltip(strings.Join(facts, "  ·  "))
					if v.opts.mode == localPrintMode {
						release := first(song.Album, "未知专辑")
						if song.Release != "" {
							release += " · MB " + song.Release
						}
						if song.Discogs != "" {
							release += " · Discogs " + song.Discogs
						}
						ui.Text(release).Style(caption).Tooltip(release + "\n" + song.Path)
					}
					text := "标签中无歌词"
					if song.HasLyrics {
						text = "标签中有歌词"
					}
					if song.HasCover {
						text += "  ·  有封面"
					} else {
						text += "  ·  无封面"
					}
					ui.Show(func() bool { return !compact() }, func() {
						ui.Text(text).Style(caption)
						ui.Text(filepath.Dir(song.Path)).Style(caption).Tooltip(song.Path)
					})
				})
			}
		})
	})
	ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		if v.opts.mode == duplicateMode {
			action("arrow-up-down", "交换方向", ghost, func() { reverse.Set(!reverse.Peek()) }).Style(smallStyle)
		}
		ui.Show(func() bool { return active.Get() != "" }, func() { ui.Text(func() string { return timeCode(player.ms.Get()) }).Style(caption) })
		ui.Spacer()
		if v.opts.mode == localPrintMode {
			action("list-filter", "选中这两首", gentle, func() { a.collectionScope(v, []int{r.rows[item.Kind][v.focus]}) })
			return
		}
		action("", "预览这一对", gentle, func() { a.previewTransfers(v, []int{r.rows[item.Kind][v.focus]}, reverse.Peek()) }).Disabled(item.Kind == organize.Editions || item.Kind == organize.Releases).Tooltip("将来源中选定的内容带到目标。版本冲突不迁移")
	})
}

func (a *App) collectionScope(v *collectionView, rows []int) {
	report := v.report
	w := a.organizer.Peek()
	name := v.opts.mode + " · " + report.findings[rows[0]].Kind
	go func() {
		seen := map[int64]bool{}
		var ids []int64
		for _, i := range rows {
			if a.ctx.Err() != nil {
				return
			}
			for _, j := range report.findings[i].Members {
				id := report.songs[j].ID
				if id > 0 && !seen[id] {
					ids = append(ids, id)
					seen[id] = true
				}
			}
		}
		scope := &resultScope{ids: library.IndexedIDs(ids), label: name}
		a.c.Post(func() {
			if a.organizer.Peek() != w || a.ctx.Err() != nil {
				return
			}
			a.organizer.Set(nil)
			a.clearChecks()
			a.search.Set("")
			a.filter.Set("all")
			a.work.selectScope = scope
			a.work.scope.Set(scope)
			a.refresh(0, true)
		})
	}()
}
