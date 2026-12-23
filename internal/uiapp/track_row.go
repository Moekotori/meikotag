package uiapp

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

const (
	trackHeight = 60
	trackCover  = 42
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

func (a *App) albumColumn() bool { return a.c.Size().Get().Width >= 1330 }
func (a *App) tightList() bool   { return a.c.Size().Get().Width < 1110 }
func (a *App) numberWidth() s.Length {
	return s.Px(max(25, min(58, float32(len(strconv.Itoa(a.ids.Get().Len())))*8)))
}
func (a *App) trackHeadings() {
	ui.DynamicOn(a.columnSlice, a.columnHeadings)
}
func (a *App) columnHeadings(p columnPart) {
	ui.Row().Style(columns, rowline, s.Height(36), s.Margin(0, 0, 4, 0), s.NoShrink(true)).Children(func() {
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
				ui.Text(name).Style(s.SingleLine(true), s.MinWidth(0))
				if !alignEnd {
					arrow()
				}
			})
		}
		ui.Text("#").Style(caption, s.Width(a.numberWidth), s.TextAlign(s.Center), s.NoShrink(true))
		heading("title", "曲名", grow, false)
		if p.layout != nil {
			for _, k := range p.layout.keys[p.start:p.end] {
				name := displayField(k)
				if k == "@TIME" {
					name = "时长"
				}
				heading("field/"+k, name, colStyle(k), false)
			}
			return
		}
		ui.Show(a.albumColumn, func() { heading("album", "专辑", albumCol, false) })
		heading("format", "格式", s.Of(soundCol, s.When(a.tightList, s.Width(78))), false)
		ui.Text("歌词").Style(caption, lyricCol)
		heading("duration", "时长", timeCol, true)
	})
}

// Prefer the differing part of the path. "CD 1/track.flac" next to
// "CD 2/track.flac" needs the folder, while copies in one folder need
// the file name. Leave the full path available on hover.
func trackLocation(t media.Summary, peer string) string {
	if peer == "" {
		if t.Title == "" && t.LibraryTitle == "" {
			return filepath.Base(filepath.Dir(t.Path))
		}
		return ""
	}
	name, other := filepath.Base(t.Path), filepath.Base(peer)
	if !strings.EqualFold(name, other) {
		return name
	}
	dir, otherDir := filepath.Dir(t.Path), filepath.Dir(peer)
	suffix := name
	for {
		left, right := filepath.Base(dir), filepath.Base(otherDir)
		if !strings.EqualFold(left, right) || filepath.Dir(dir) == dir || filepath.Dir(otherDir) == otherDir {
			if volume := filepath.VolumeName(dir); volume != "" && filepath.Dir(dir) == dir {
				left = volume + string(filepath.Separator)
			}
			return filepath.Join(left, suffix)
		}
		suffix = filepath.Join("…", name)
		dir, otherDir = filepath.Dir(dir), filepath.Dir(otherDir)
	}
}

func (a *App) song(t media.Summary, row ui.ListRow, hits map[string]ui.Element, p columnPart, peer string) {
	id := t.ID
	location := trackLocation(t, peer)
	dirty := func() bool { return a.dirty.Has(id) }
	selected := func() bool { return a.selectAll.Get() != a.checked.Has(id) }
	// Read only the three displayed fields. Building e.track() on each
	// keystroke would copy every tag, including multi-track lyrics.
	field := func(k, fallback string) string {
		if !dirty() {
			return fallback
		}
		if row.Selected() {
			if e := a.current.Get(); e != nil && e.record.ID == id {
				e.fields.Get()
			}
		}
		d := a.drafts[id]
		if d.view != nil {
			switch k {
			case "TITLE":
				return d.view.Track.Title
			case "ARTIST":
				return d.view.Track.Artist
			case "ALBUM":
				return d.view.Track.Album
			}
		}
		if v, ok := d.patch.Tags[k]; ok {
			if k == "ARTIST" {
				return strings.Join(v, " / ")
			}
			return firstValue(v)
		}
		return fallback
	}
	titleText := func() string { v := t; v.Title = field("TITLE", t.Title); return v.DisplayTitle() }
	album := func() string { return field("ALBUM", t.Album) }
	artist := func() string { return field("ARTIST", t.Artist) }
	subtitle := func() string { return byline(artist(), album()) }
	playing := func() bool { return row.Selected() && a.player.playing.Get() }
	ui.Row().Style(columns, s.Height(trackHeight),
		a.rowFill(selected, cobalt.Alpha(.045), cobalt.Alpha(.07)),
		a.rowFill(row.Selected, tint.Alpha(.72), cobalt.Alpha(.16)), s.When(row.Selected, s.Radius(4)), wash).Children(func() {
		selectionMark(row.Selected, 15)
		hovering := ui.NewSignal(false)
		ui.Box().Style(s.Width(a.numberWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Height(34), s.Cursor(s.CursorPointer)).
			OnHover(hovering.Set).OnClick(func() { a.toggleRow(id, ui.Untrack(row.Index)) }).
			Label(func() string { return "勾选 " + titleText() }).Role(ui.RoleCheckBox).Checked(selected).Tooltip("勾选曲目  ·  Shift 连选").Children(func() {
			ui.Show(func() bool { return a.choosing() || hovering.Get() }, func() {
				ui.DynamicOn(selected, func(on bool) {
					if on {
						icon("square-check", 18).Style(s.TextColor(blue), appear)
					} else {
						icon("square", 18).Style(s.TextColor(muted))
					}
				})
			}, func() {
				ui.Show(playing, func() { icon("audio-lines", 17).Style(s.TextColor(blue), appear) }, func() {
					ui.Text(func() string { return strconv.Itoa(row.Index() + 1) }).Style(caption, figures, s.TextAlign(s.Center), s.When(row.Selected, s.TextColor(blue)), wash)
				})
			})
		})
		ui.Row().Style(grow, s.Gap(11)).Children(func() {
			a.thumbs.thumbnail(t, trackCover)
			ui.Column().Style(grow, s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Show(dirty, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(amber), feedback).Tooltip("有未保存的修改")
					})
					a.cellView(id, "TITLE", hits, grow, func() ui.Element {
						return ui.Text(titleText).Style(label, grow, s.FontSize(14.5), s.FontWeight(s.Medium), s.TextColor(ink), s.When(row.Selected, s.FontWeight(s.Semibold), s.TextColor(blue)), wash).Tooltip(t.Path)
					})
				})
				a.cellView(id, "ARTIST", hits, s.Width(s.Fill), func() ui.Element {
					line := func() string {
						if p.layout != nil || a.albumColumn() {
							return first(artist(), "未知艺术家")
						}
						return subtitle()
					}
					if location == "" {
						return ui.Text(line).Style(caption, s.FontSize(12.5)).Tooltip(subtitle)
					}
					return ui.Row().Style(s.Width(s.Fill), s.Gap(5)).Tooltip(t.Path).Children(func() {
						ui.Text(line).Style(caption, s.MaxWidth(s.Percent(42)), s.MinWidth(0))
						ui.Text("·").Style(caption, s.NoShrink(true))
						ui.Text(location).Style(caption, grow, s.FontSize(11.5))
					})
				})
			})
		})
		if p.layout != nil {
			a.extraCells(t, p.layout.keys[p.start:p.end], hits)
			return
		}
		ui.Show(a.albumColumn, func() {
			a.cellView(id, "ALBUM", hits, albumCol, func() ui.Element {
				return ui.Text(func() string { return first(album(), "—") }).Style(label, albumCol, s.FontSize(13), s.TextColor(body)).Tooltip(album)
			})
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
		hasLyrics := ui.NewMemo(func() bool {
			if dirty() {
				if row.Selected() {
					if e := a.current.Get(); e != nil && e.record.ID == id {
						e.fields.Get()
					}
				}
				d := a.drafts[id]
				if d.lyricsKnown {
					return d.hasLyrics
				}
				// Imported table drafts may not have been opened yet.
				for k, v := range d.patch.Tags {
					if media.IsOriginal(k) && len(v) > 0 {
						return true
					}
				}
			}
			return t.HasLyrics
		}).Get
		tip := func() string {
			if t.Modified < 0 {
				return "曲库中的歌词状态，打开后核对文件"
			}
			if hasLyrics() {
				return "编辑歌词"
			}
			return "添加歌词"
		}
		ui.Button("").Style(ghost, lyricCol, s.Height(32), s.Padding(0), s.TextColor(muted), s.Hover(s.TextColor(blue))).
			OnClick(func() { a.editSongLyrics(id) }).Label(tip).Tooltip(tip).Children(func() {
			ui.Show(hasLyrics, func() {
				icon("captions", 16).Style(s.TextColor(body), s.When(row.Selected, s.TextColor(blue)))
			}, func() {
				icon("plus", 14).Style(s.TextColor(muted.Alpha(.78)))
			})
		})
		duration := timeCode(t.Millis)
		if t.Millis <= 0 {
			duration = "—"
		}
		ui.Text(duration).Style(label, timeCol, s.FontSize(13), s.TextColor(muted), s.When(row.Selected, s.TextColor(blue)), wash)
	}).Label(func() string {
		name := titleText()
		if who := artist(); who != "" {
			name += " · " + who
		}
		if location != "" {
			name += " · " + location
		}
		return name
	})
}
