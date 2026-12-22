package uiapp

import (
	"context"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (g *pictureEditor) sidebar() {
	ui.Column().Style(s.Width(264), s.Gap(9)).Children(func() {
		ui.Row().Style(s.Gap(7), s.NoShrink(true)).Children(func() {
			action("plus", "添加图片", gentle, func() { g.pick(nil) }).Disabled(g.busy.Get).Style(smallStyle)
			ui.Spacer()
			step := func(delta int) {
				i := slices.Index(g.rows, g.chosen.Peek())
				if i < 0 || i+delta < 0 || i+delta >= len(g.rows) {
					return
				}
				g.rows[i], g.rows[i+delta] = g.rows[i+delta], g.rows[i]
				g.rev.Update(inc)
			}
			tool("arrow-up", "上移图片", func() { step(-1) }).Disabled(func() bool { g.rev.Get(); return g.busy.Get() || slices.Index(g.rows, g.chosen.Get()) <= 0 })
			tool("arrow-down", "下移图片", func() { step(1) }).Disabled(func() bool { g.rev.Get(); return g.busy.Get() || slices.Index(g.rows, g.chosen.Get()) >= len(g.rows)-1 })
		})
		ui.ScrollView().Style(grow, s.Gap(6), s.Padding(0, 8, 0, 0)).Children(func() {
			ui.DynamicOn(g.rev.Get, func(_ int) {
				main := g.list().MainIndex()
				for i, x := range g.rows {
					active := func() bool { return g.chosen.Get() == x }
					ui.Button("").Label(fmt.Sprintf("第 %d 张图片", i+1)).OnClick(func() { g.chosen.Set(x) }).
						Style(ghost, s.Height(68), s.Padding(8), s.Gap(10), s.Justify(s.Start), s.NoShrink(true), s.When(active, s.Background(tint))).Children(func() {
						ui.DynamicOn(x.thumb.Get, func(b *ui.Bitmap) { albumImage(b, 50, 4) })
						ui.Column().Style(grow, s.Gap(6)).Children(func() {
							ui.Text(fmt.Sprintf("%02d   %s", i+1, pictureKinds[x.kind.Peek()])).Style(label, s.When(active, s.TextColor(blue)))
							ui.Text(func() string { return first(x.desc.Get(), bytesLabel(int64(len(x.original.Data)))) }).Style(caption, s.SingleLine(true)).Tooltip(x.desc.Get)
						})
						if i == main {
							tag("主图", blue, tint)
						}
					})
				}
			})
		})
	})
}
func (g *pictureEditor) detail(e *editor, x *pictureRow) {
	data := x.original.Data
	ctx, cancel := context.WithCancel(g.ctx)
	ui.OnCleanup(cancel)
	full := ui.NewSignal[*ui.Bitmap](nil)
	go func() {
		b := decodeFor(ctx, data, 580)
		if ctx.Err() == nil {
			g.a.c.Post(func() {
				if ctx.Err() == nil {
					full.Set(b)
				}
			})
		}
	}()
	ui.Column().Style(grow, s.Gap(12)).Children(func() {
		ui.Box().Style(grow, s.Background(mist), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() {
			ui.DynamicOn(full.Get, func(b *ui.Bitmap) {
				if b != nil {
					ui.Image(b).Fit(ui.Contain).Label("所选图片预览").Style(s.Width(s.Percent(100)), s.Height(s.Percent(100)))
				} else {
					ui.DynamicOn(x.thumb.Get, func(thumb *ui.Bitmap) {
						if thumb != nil {
							containedImage(thumb, 120)
						} else {
							ui.Spinner()
						}
					})
				}
			})
		})
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Text(coverDescription(data, true)).Style(caption, grow, s.MaxLines(2))
			action("replace", "替换", button, func() { g.pick(x) }).Style(smallStyle).Disabled(g.busy.Get)
			tool("download", "导出这张图", func() { g.a.exportPicture(e, data, fmt.Sprintf("image-%02d", slices.Index(g.rows, x)+1)) })
			tool("trash-2", "移除这张图", func() {
				i := slices.Index(g.rows, x)
				if i < 0 {
					return
				}
				g.rows = slices.Delete(g.rows, i, i+1)
				g.selectIndex(i)
			}).Style(s.TextColor(danger)).Disabled(g.busy.Get)
		})
		ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.Button("").Style(button, s.Width(146), s.Padding(0, 10), s.Height(36)).Label("图片类型").Menu(func(m *ui.Menu) { g.menu(x, m) }).Children(func() {
				ui.Text(func() string { return pictureKinds[x.kind.Get()] }).Style(label, grow)
				icon("chevron-down", 14)
			})
			ui.TextInput(x.desc).Label("图片描述").Placeholder("图片描述（可选）").Style(fieldStyle, grow)
		})
	})
}
