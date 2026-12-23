package uiapp

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func artHint(old, next *artPreview) string {
	if next == nil || old == nil || old.image == nil {
		return ""
	}
	if bytes.Equal(old.data, next.data) {
		return "相同文件"
	}
	text := "不同设计"
	if old.sig.Similar(next.sig) {
		text = "构图相似"
	}
	if (media.Record{Summary: media.Summary{HasCover: true}, Cover: old.data}).CoverDowngrade(next.data) {
		text += " · 分辨率较低"
	}
	return text
}

func (a *App) releaseArtDialog(w *organizer, panel ui.Element) {
	panel.Style(s.Width(916), s.Height(606))
	p := w.art
	client, ok := a.online.(releaseArtClient)
	if !ok {
		ui.Text("当前来源不支持图片检索").Style(caption)
		return
	}
	ctx, stop := context.WithCancel(a.ctx)
	ui.OnCleanup(stop)
	pending := a.drafts[w.ids[0]]
	info := ui.NewSignal("正在读取发行图片列表与首曲原图…")
	loaded := ui.NewSignal(false)
	left, right := ui.NewSignal[*artPreview](nil), ui.NewSignal[*artPreview](nil)
	idx := ui.NewSignal(-1)
	rev := ui.NewSignal(len(p.selected))
	kind := ui.NewSignal(byte(0))
	empty := ui.NewSignal(w.empty)
	var abort context.CancelFunc
	hints := map[int]string{}
	show := func(i int) {
		if i < 0 || i >= len(p.choices) {
			return
		}
		if abort != nil {
			abort()
		}
		v := p.choices[i]
		selected, has := p.selected[i]
		k := v.Kind
		if has {
			k = selected.Kind
		}
		kind.Set(k)
		idx.Set(i)
		right.Set(nil)
		info.Set("正在读取所选图片…")
		request, cancel := context.WithCancel(ctx)
		abort = cancel
		old := left.Peek()
		go func() {
			var err error
			raw := selected.Data
			if !has {
				raw, err = a.online.AlbumCover(request, v.Album())
			}
			var img artPreview
			if err == nil {
				img, err = compareArt(request, raw)
			}
			hint := ""
			if err == nil {
				hint = artHint(old, &img)
			}
			a.c.Post(func() {
				if request.Err() != nil || a.organizer.Peek() != w {
					return
				}
				if err != nil {
					info.Set(err.Error())
					return
				}
				right.Set(&img)
				hints[i] = hint
				info.Set(first(hint, "请核对图片与类型") + "  ·  " + v.Source)
				rev.Update(inc)
			})
		}()
	}
	go func() {
		original, e := a.coverSample(ctx, w.ids[0], pending)
		items := p.choices
		var err error
		if items == nil {
			items, err = client.ReleaseArt(match.WithDiscogsToken(ctx, p.token), p.album)
		}
		a.c.Post(func() {
			if ctx.Err() != nil || a.organizer.Peek() != w {
				return
			}
			if e != nil {
				info.Set("原图读取失败 · " + e.Error())
				return
			}
			left.Set(&original)
			if err != nil {
				info.Set(err.Error())
				return
			}
			p.choices = items
			p.token = ""
			loaded.Set(true)
			info.Set("点击候选加载图片。构图比较仅供参考。")
		})
	}()
	ui.Text(fmt.Sprintf("%s  ·  %s  ·  %s  ·  %d 首", p.album.Source, p.album.Title, p.album.ID, len(w.ids))).Style(subhead, s.SingleLine(true))
	ui.Row().Style(grow, s.Gap(12), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Width(264), border, s.Radius(7), s.Overflow(s.Clip)).Children(func() {
			ui.Show(loaded.Get, func() {
				indexes := make([]int, len(p.choices))
				for j := range indexes {
					indexes[j] = j
				}
				list := ui.List(indexes, func(i int) string { return strconv.Itoa(i) }, func(i int, _ ui.ListRow) {
					v := p.choices[i]
					ui.Column().Style(s.Padding(9, 11), s.Gap(5), rowline, s.When(func() bool { return idx.Get() == i }, s.Background(mist))).OnClick(func() { show(i) }).Children(func() {
						ui.Text(func() string {
							rev.Get()
							prefix, k := "", v.Kind
							if x, ok := p.selected[i]; ok {
								prefix = "已选 · "
								k = x.Kind
							}
							return fmt.Sprintf("%02d   %s%s", i+1, prefix, pictureKinds[k])
						}).Style(label, s.SingleLine(true))
						ui.Text(func() string { rev.Get(); return first(hints[i], first(v.Name, v.Source)) }).Style(caption, s.SingleLine(true)).Tooltip(v.Name)
					})
				}).RowHeight(61)
				list.Style(grow).Label("发行图片候选")
				candidateKeys(len(p.choices), idx.Peek, func(i int) { show(i); list.ScrollTo(i, 0) })
			})
		})
		for i, sig := range []*ui.Signal[*artPreview]{left, right} {
			ui.Column().Style(grow, s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text([]string{"首曲当前主图", "所选图片"}[i]).Style(label)
				ui.Column().Style(grow, s.Width(s.Percent(100)), s.Align(s.Center), s.Justify(s.Center), s.Background(mist), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
					ui.DynamicOn(sig.Get, func(v *artPreview) {
						if v == nil || v.image == nil {
							icon("image", 32)
							return
						}
						ui.Image(v.image).Fit(ui.Contain).Style(s.Width(s.Percent(100)), s.Height(s.Percent(100)))
					})
				})
				ui.Text(func() string {
					if pic := sig.Get(); pic != nil {
						return pic.desc
					}
					return " "
				}).Style(caption, s.SingleLine(true))
			})
		}
	})
	ui.Text(info.Get).Style(caption, s.SingleLine(false), s.MaxLines(2)).Tooltip(info.Get)
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Checkbox(empty, "保留已有主封面")
		ui.Spacer()
		picked := func() bool { rev.Get(); _, ok := p.selected[idx.Get()]; return ok }
		ui.Button("").Label("新图片类型").Style(button, s.Gap(6)).Disabled(func() bool { return right.Get() == nil || picked() }).Children(func() {
			ui.Text(func() string { return pictureKinds[kind.Get()] })
			icon("chevron-down", 13)
		}).Menu(func(m *ui.Menu) {
			for _, k := range []byte{3, 4, 5, 6, 8, 18, 0} {
				m.Item(pictureKinds[k]).Radio(k == kind.Peek()).OnClick(func() { kind.Set(k) })
			}
		})
		ui.Button("").Label("加入或移除图片").Style(button).Disabled(func() bool { return right.Get() == nil }).OnClick(func() {
			if v := right.Peek(); v != nil {
				if err := p.toggle(idx.Peek(), media.Picture{Kind: kind.Peek(), Data: v.data}); err != nil {
					a.notice(err)
					return
				}
				rev.Update(inc)
			}
		}).Children(func() {
			ui.Text(func() string {
				if picked() {
					return "移除所选"
				}
				return "加入所选"
			})
		})
		ui.Text(func() string { rev.Get(); return fmt.Sprintf("%d 张", len(p.selected)) }).Style(caption)
		dialogAction("image", "预览图片变更", func() {
			w.empty = empty.Peek()
			a.organizer.Set(nil)
			a.preparePlan(planOptions{mode: albumCoverMode, ids: w.ids, edition: p.album.Edition(), gallery: p.selectedPics(), empty: w.empty, returnTo: w})
		}, func() bool { rev.Get(); return !loaded.Get() || len(p.selected) == 0 })
	})
}
