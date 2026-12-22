package uiapp

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

const (
	trackHeight = 64
	trackCover  = 46
)

// The header and every virtualized row use the same widths. A small window
// folds the album into the byline and keeps the duration and lyrics visible.
var (
	columns  = s.Of(s.Gap(10), s.Padding(0, 11), s.Width(s.Fill))
	albumCol = s.Of(s.Width(s.Percent(23)), s.NoShrink(true))
	soundCol = s.Of(s.Width(113), s.NoShrink(true))
	timeCol  = s.Of(s.Width(57), s.NoShrink(true), s.TextAlign(s.End), figures)
	lyricCol = s.Of(s.Width(34), s.NoShrink(true), s.TextAlign(s.Center))
)

func (a *App) albumColumn() bool  { return a.c.Size().Get().Width >= 1330 }
func (a *App) numberColumn() bool { return a.c.Size().Get().Width >= 1490 }
func (a *App) tightList() bool    { return a.c.Size().Get().Width < 1060 }
func (a *App) numberWidth() s.Length {
	if a.choosing() {
		return s.Px(23)
	}
	return s.Px(max(24, min(60, float32(len(strconv.Itoa(a.ids.Get().Len())))*8)))
}

func (a *App) trackHeadings() {
	ui.Row().Style(columns, rowline, s.Height(31), s.Margin(0, 0, 4, 0), s.NoShrink(true)).Children(func() {
		heading := func(key, name string, width s.Attr, alignEnd bool) {
			on := func() bool { return a.sort.Get() == key }
			ui.Button("").Label("按"+name+"排序").Tooltip("按"+name+"排序，再次点击切换方向").
				OnClick(func() { a.sortBy(key) }).
				Style(ghost, width, s.Height(26), s.Padding(0), s.Gap(3), s.Justify(s.Start), s.TextColor(muted), s.FontSize(12),
					s.When(on, s.TextColor(blue))).Children(func() {
				if alignEnd {
					ui.Spacer()
				}
				arrow := func() {
					ui.Show(on, func() {
						ui.DynamicOn(a.desc.Get, func(desc bool) {
							ico := "arrow-up"
							if desc {
								ico = "arrow-down"
							}
							icon(ico, 13).Style(feedback)
						})
					})
				}
				if alignEnd {
					arrow()
				}
				ui.Text(name).Style(s.NoWrap(true))
				if !alignEnd {
					arrow()
				}
			})
		}
		ui.Show(func() bool { return a.numberColumn() || a.choosing() }, func() {
			ui.Text("#").Style(caption, s.Width(a.numberWidth), s.TextAlign(s.Center), s.NoShrink(true))
		})
		heading("title", "曲名", grow, false)
		ui.Show(a.albumColumn, func() { heading("album", "专辑", albumCol, false) })
		heading("format", "格式", s.Of(soundCol, s.When(a.tightList, s.Width(78))), false)
		ui.Text("歌词").Style(caption, lyricCol)
		heading("duration", "时长", timeCol, true)
	})
}

func (a *App) song(t media.Summary, row ui.ListRow) {
	id := t.ID
	dirty := func() bool { return a.dirty.Has(id) }
	selected := func() bool { return a.selectAll.Get() != a.checked.Has(id) }
	ui.Row().Style(columns, s.Height(trackHeight)).Children(func() {
		ui.Show(a.choosing, func() {
			ui.Button("").Label("勾选 "+t.DisplayTitle()).Style(ghost, s.Padding(0), s.Height(31), s.Width(a.numberWidth), feedback).
				OnClick(func() { a.toggleRow(id, ui.Untrack(row.Index)) }).Children(func() {
				ui.DynamicOn(selected, func(on bool) {
					if on {
						icon("square-check", 17).Style(s.TextColor(blue), appear)
					} else {
						icon("square", 17).Style(s.TextColor(muted))
					}
				})
			})
		}, func() {
			ui.Show(a.numberColumn, func() {
				ui.Text(func() string { return strconv.Itoa(row.Index() + 1) }).Style(caption, figures, s.Width(a.numberWidth),
					s.TextAlign(s.Center), s.When(row.Selected, s.TextColor(blue)), wash)
			})
		})
		ui.Row().Style(grow, s.Gap(12)).Children(func() {
			a.thumbs.thumbnail(t, trackCover)
			ui.Column().Style(grow, s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Show(dirty, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(amber), feedback).Tooltip("有未保存的修改")
					})
					ui.Text(t.DisplayTitle()).Style(subhead, s.FontSize(15), s.When(row.Selected, s.TextColor(blue)), wash).Tooltip(t.Path)
				})
				by := byline(t.Artist, t.Album)
				ui.Text(func() string {
					if a.albumColumn() {
						return first(t.Artist, "未知艺术家")
					}
					return by
				}).
					Style(caption, s.FontSize(13)).Tooltip(by)
			})
		})
		ui.Show(a.albumColumn, func() {
			ui.Text(first(t.Album, "—")).Style(label, albumCol, s.FontSize(13), s.TextColor(body)).Tooltip(t.Album)
		})
		q := quality(t)
		rate := ""
		if t.Kbps > 0 {
			rate = fmt.Sprintf("%d kbps", t.Kbps)
		}
		info := strings.TrimSpace(t.Format + "  " + q + "  " + rate)
		ui.Column().Style(soundCol, s.Gap(3), s.When(a.tightList, s.Width(78))).Tooltip(info).Children(func() {
			ui.Text(t.Format).Style(caption, s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(body))
			if q != "" || rate != "" {
				ui.Text(func() string {
					if a.tightList() && rate != "" {
						return rate
					}
					return first(q, rate)
				}).Style(caption, figures, s.FontSize(11.5))
			}
		})
		tip, col := "添加歌词", muted.Alpha(.43)
		if t.HasLyrics {
			tip, col = "编辑歌词", blue
		}
		if t.Modified < 0 {
			tip = "ECHO 歌词状态，打开后核对文件"
		}
		tool("captions", tip, func() { a.active.Set(id); a.tab.Set("lyrics") }).Style(lyricCol, s.TextColor(col))
		duration := timeCode(t.Millis)
		if t.Millis <= 0 {
			duration = "—"
		}
		ui.Text(duration).Style(label, timeCol, s.FontSize(13), s.TextColor(muted), s.When(row.Selected, s.TextColor(blue)), wash)
	}).Label(fmt.Sprintf("%s · %s", t.DisplayTitle(), t.Artist))
}
