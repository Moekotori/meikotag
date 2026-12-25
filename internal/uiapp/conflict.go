package uiapp

import (
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

func (a *App) conflictDialog(e *editor, panel ui.Element) {
	panel.Style(s.Width(792), s.MaxWidth(s.Percent(92)), s.Height(498), s.MaxHeight(s.Percent(87)), s.Padding(22), s.Gap(12), s.Radius(14), enter)
	closeDialog := func() { a.conflict.Set(nil) }
	dialogTitle("list-checks", "文件已被其他程序修改", closeDialog)
	ui.Text(e.record.Path).Style(caption).Tooltip(e.record.Path)
	ui.Text("勾选要保留的草稿字段，其余使用磁盘值。确认只更新草稿，保存时会再次核对文件。").Style(caption)
	keep := map[string]*ui.Signal[bool]{}
	ui.Box().Style(grow, border, s.Radius(7), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Padding(9, 12), s.NoShrink(true), s.Gap(12), s.Background(tint)).Children(func() {
			ui.Text("保留草稿").Style(caption, s.Width(126))
			ui.Text("当前磁盘值").Style(caption, grow)
			ui.Text("草稿值").Style(caption, grow)
		})
		ui.ScrollView().Style(grow).Children(func() {
			show := func(key, name, left, right string) {
				v := ui.NewSignal(false)
				keep[key] = v
				x, y := diffExcerpt(left, right)
				ui.Row().Style(rowline, s.NoShrink(true), s.Padding(11, 12), s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Checkbox(v, name).Style(s.Width(126)).Tooltip(key)
					for _, val := range []string{x, y} {
						ui.Text(val).Style(grow, s.FontSize(13), s.LineHeight(1.55), s.TextColor(body))
					}
				})
			}
			for _, key := range slices.Sorted(maps.Keys(e.patch.Tags)) {
				show(key, fieldName(key), strings.Join(e.record.Tags[key], " · "), strings.Join(e.patch.Tags[key], " · "))
			}
			if e.patch.ChangeCover {
				left, right := "无封面", "移除封面"
				if e.record.HasCover {
					left = "现有封面  " + bytesLabel(int64(len(e.record.Cover)))
				}
				if len(e.patch.Cover) > 0 {
					right = "新封面  " + bytesLabel(int64(len(e.patch.Cover)))
				}
				if e.patch.Pictures != nil {
					right = gallerySummary(e.patch.Pictures)
					if e.galleryLabel != "" {
						left = e.galleryLabel
						if e.patch.PictureBase != e.diskGallery {
							left += "（图集已变更）"
						}
					}
				}
				show("", "封面", left, right)
			}
		})
	})
	ui.Row().Style(s.NoShrink(true), s.Gap(9), s.Justify(s.End)).Children(func() {
		action("", "暂不处理", button, closeDialog)
		action("", "按勾选更新草稿", primary, func() {
			if a.current.Peek() != e || !a.canWrite() {
				return
			}
			p := media.Patch{Tags: media.Tags{}}
			for k, v := range keep {
				if !v.Peek() {
					continue
				}
				if k == "" {
					p.ChangeCover = true
					p.Cover = e.patch.Cover
					p.Pictures = e.patch.Pictures
					p.PictureBase = e.diskGallery
					continue
				}
				if !slices.Equal(e.patch.Tags[k], e.record.Tags[k]) {
					p.Tags[k] = e.patch.Tags[k]
				}
			}
			closeDialog()
			e.stale = false
			e.patch = p
			a.changed(e)
			a.load(e.record.ID)
			a.c.Toast("已更新草稿，磁盘文件未改动")
		}).Disabled(func() bool {
			for _, v := range keep {
				if v.Get() {
					return false
				}
			}
			return true
		})
	})
}
