package uiapp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

// The first column stays pinned. Page the other columns as a group so
// selection and inline editing stay aligned even at the minimum width.
type columnPart struct {
	layout     *columnLayout
	prev       int
	start, end int
}

func colWidth(k string) int {
	switch k {
	case "TRACKNUMBER", "DISCNUMBER", "BPM", "@BITS", "@FORMAT", "@COVER", "@LYRICS":
		return 65
	case "DATE", "@RATE", "@KBPS", "@TIME", "@SIZE", "INITIALKEY", "TRACKTOTAL", "DISCTOTAL":
		return 94
	case "ISRC", "ALBUMARTIST", "ALBUM", "@FILE", "@FOLDER":
		return 148
	default:
		return 124
	}
}
func colStyle(k string) s.Attr { return s.Of(s.Width(float32(colWidth(k))), s.NoShrink(true)) }
func (a *App) columnSlice() columnPart {
	layout := a.work.columns.Get()
	if layout == nil {
		return columnPart{}
	}
	w := int(a.c.Size().Get().Width)
	nav := 58
	if w >= 1160 {
		nav = min(216, max(172, w*131/1000))
	}
	space := w - nav - min(680, max(399, w*357/1000)) - 255
	return layout.page(space, a.work.part.Get())
}

// Rebuild from the left edge. Column widths differ and the last page may
// contain a single column. Going back must restore the exact previous page.
func (layout *columnLayout) page(space, anchor int) columnPart {
	p := columnPart{layout: layout}
	for {
		free := space
		for p.end < len(layout.keys) {
			free -= colWidth(layout.keys[p.end]) + 10
			if free < 0 && p.end > p.start {
				break
			}
			p.end++
		}
		if p.end > anchor || p.end == len(layout.keys) {
			return p
		}
		p.prev, p.start = p.start, p.end
	}
}
func (a *App) setColumns(keys []string) {
	a.work.part.Set(0)
	a.cell.Set(cellTarget{})
	if keys == nil {
		a.work.columns.Set(nil)
	} else {
		a.work.columns.Set(&columnLayout{keys})
	}
	if k, ok := strings.CutPrefix(a.sort.Peek(), "field/"); ok && k != "@FILE" && k != "TRACKNUMBER" && !slices.Contains(keys, k) {
		a.sort.Set("")
		a.desc.Set(false)
	}
	a.work.config.Columns = keys
	a.work.encoded = ""
	a.savePrefs()
}

func (a *App) columnBar() {
	ui.DynamicOn(a.columnSlice, func(p columnPart) {
		if p.layout == nil {
			return
		}
		n := len(p.layout.keys)
		ui.Row().Style(s.Gap(5), s.Padding(0, 13), s.NoShrink(true), s.Height(33)).Children(func() {
			action("table-2", "调整列", ghost, func() { a.openSheet(columnsMode) }).Style(smallStyle, s.TextColor(blue))
			if p.start > 0 || p.end < n {
				tool("chevron-left", "前一组列", func() { a.work.part.Set(p.prev) }).Disabled(p.start == 0).Style(s.Width(24))
				ui.Text(fmt.Sprintf("%d–%d / %d", p.start+1, p.end, n)).Style(caption, figures)
				tool("chevron-right", "后一组列", func() { a.work.part.Set(p.end) }).Disabled(p.end == n).Style(s.Width(24))
			}
			ui.Spacer()
			action("", "按碟号和音轨排序", ghost, func() { a.sortBy("field/TRACKNUMBER") }).Style(smallStyle)
			tool("x", "恢复默认列", func() { a.setColumns(nil) })
		})
	})
}

func (a *App) columnsDialog(req *sheetRequest, panel ui.Element) {
	panel.Style(s.Width(604), s.MaxWidth(s.Percent(94)), s.Height(626), s.MaxHeight(s.Percent(90)), s.Padding(22), s.Gap(12), s.Radius(12), enter)
	close := func() { a.work.dialog.Set(nil) }
	dialogTitle("table-2", modeLabel(columnsMode), close)
	name := ui.NewSignal("")
	rev := ui.NewSignal(0)
	var rows []*ui.Signal[string]
	load := func(v recipe) {
		name.Set(v.Name)
		rows = nil
		for _, key := range v.Columns {
			rows = append(rows, ui.NewSignal(key))
		}
		rev.Update(inc)
	}
	load(req.initial)
	current := func() recipe {
		v := recipe{Name: name.Peek(), Mode: columnsMode}
		for _, k := range rows {
			v.Columns = append(v.Columns, organize.FieldKey(k.Peek()))
		}
		return v
	}
	a.recipeBar(columnsMode, name, current, load)
	ui.Text("曲名与艺术家固定在左侧。双击编辑标签，文件信息列只读。").Style(caption)
	ui.ScrollView().Style(grow, s.Gap(6), s.Padding(0, 7, 4, 0)).Children(func() {
		ui.DynamicOn(rev.Get, func(_ int) {
			for i, k := range rows {
				lbl := fmt.Sprintf("第 %d 列", i+1)
				ui.Row().Style(s.Gap(7), s.Height(38), s.NoShrink(true)).Children(func() {
					ui.Text(fmt.Sprintf("%02d", i+1)).Style(caption, figures, s.Width(24))
					fieldControl(k, true, lbl, s.Width(196))
					ui.Text(func() string { return k.Get() }).Style(caption, grow, s.FontSize(11.5))
					move := func(j int) { rows[j], rows[i] = rows[i], rows[j]; rev.Update(inc) }
					tool("arrow-up", "上移"+lbl, func() { move(i - 1) }).Disabled(i == 0)
					tool("arrow-down", "下移"+lbl, func() { move(i + 1) }).Disabled(i == len(rows)-1)
					tool("x", "移除"+lbl, func() { rows = slices.Delete(rows, i, i+1); rev.Update(inc) })
				})
			}
			action("plus", "添加列", gentle, func() { rows = append(rows, ui.NewSignal("")); rev.Update(inc) }).Style(smallStyle).Disabled(len(rows) >= 12)
		})
	})
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		action("rotate-ccw", "恢复默认列", ghost, func() { a.setColumns(nil); close() })
		ui.Spacer()
		action("", "取消", button, close)
		dialogAction("check-check", "应用布局", func() {
			keys := current().Columns
			if !validColumns(keys) {
				a.c.Toast("请选择 1–12 个不同的字段，曲名和艺术家已固定显示")
				return
			}
			a.setColumns(keys)
			close()
		}, nil)
	})
}

type projectedRow struct {
	t      media.Summary
	cells  map[string]string
	failed string
}

// List and sample cells need only a legible excerpt. Keep the full text in
// the editor, not in the lifetime of every visible row or tooltip.
func columnText(vs []string) string {
	const limit = 640
	if len(vs) == 1 && len(vs[0]) <= limit {
		return vs[0]
	}
	var out strings.Builder
	for i, v := range vs {
		if i > 0 {
			out.WriteString(" / ")
		}
		n := max(0, limit-out.Len())
		if len(v) > n {
			for n > 0 && !utf8.RuneStart(v[n]) {
				n--
			}
			out.WriteString(v[:n])
			out.WriteString("…")
			break
		}
		out.WriteString(v)
	}
	return out.String()
}

func (a *App) extraCells(t media.Summary, keys []string, hits map[string]ui.Element) {
	initial := &projectedRow{t: t}
	detail := slices.ContainsFunc(keys, organize.NeedsTags) || t.Modified < 0
	state := ui.NewSignal(initial)
	if detail {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			summary, tags, err := a.work.fields.Read(ctx, t)
			if ctx.Err() != nil {
				return
			}
			r := &projectedRow{t: summary, cells: map[string]string{}}
			if err != nil {
				r.failed = err.Error()
			} else {
				for _, k := range keys {
					if !strings.HasPrefix(k, "@") {
						r.cells[k] = columnText(organize.Values(summary, tags, k))
					}
				}
			}
			a.c.Post(func() {
				if ctx.Err() == nil {
					state.Set(r)
				}
			})
		}()
	}
	for _, k := range keys {
		display := func() string {
			row := state.Get()
			if row.failed != "" {
				return "未核对"
			}
			if row == initial && detail && (organize.NeedsTags(k) || t.Modified < 0) {
				return "…"
			}
			summary := row.t
			if a.dirty.Has(t.ID) {
				if a.active.Get() == t.ID {
					if e := a.current.Get(); e != nil {
						e.fields.Get()
					}
				}
				d := a.drafts[t.ID]
				if v, ok := d.patch.Tags[k]; ok && !strings.HasPrefix(k, "@") {
					return first(columnText(v), "—")
				}
				if d.view != nil {
					summary.HasCover = d.view.Track.HasCover
					summary.Title, summary.Artist, summary.Album = d.view.Track.Title, d.view.Track.Artist, d.view.Track.Album
				} else if d.patch.ChangeCover {
					summary.HasCover = len(d.patch.Cover) > 0
				}
				if d.lyricsKnown {
					summary.HasLyrics = d.hasLyrics
				}
			}
			if k == "@TIME" && summary.Millis > 0 {
				return timeCode(summary.Millis)
			}
			if text, ok := row.cells[k]; ok {
				return first(text, "—")
			}
			return first(columnText(organize.Values(summary, nil, k)), "—")
		}
		value := func() ui.Element {
			return ui.Text(display).Style(label, colStyle(k), figures, s.FontSize(13)).Tooltip(func() string {
				if err := state.Get().failed; err != "" {
					return err
				}
				if k == "@TIME" {
					return "时长  ·  " + display()
				}
				return displayField(k) + "  ·  " + display()
			})
		}
		if strings.HasPrefix(k, "@") {
			value()
		} else {
			a.cellView(t.ID, k, hits, colStyle(k), value)
		}
	}
}
