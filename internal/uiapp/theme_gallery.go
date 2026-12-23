package uiapp

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) modePicker() {
	v := a.appearance
	for _, opt := range [][3]string{{"light", "明亮", "sun"}, {"dark", "深色", "moon"}, {"system", "跟随系统", "monitor"}} {
		action(opt[2], opt[1], ghost, func() {
			if v.mode.Peek() == opt[0] {
				return
			}
			v.mode.Set(opt[0])
			a.applyTheme()
			a.saveAppearanceSoon()
		}).Style(smallStyle, s.When(func() bool { return v.mode.Get() == opt[0] }, s.Background(tint), s.TextColor(blue)))
	}
}

func (a *App) appearancePage(back func()) {
	ui.Row().Style(s.NoShrink(true), s.Gap(6)).Children(func() {
		tool("arrow-left", "返回偏好设置", back)
		ui.Text("主题与背景").Style(title)
		ui.Spacer()
		a.modePicker()
	})
	ui.Row().Style(grow, s.Align(s.Stretch), s.Gap(18)).Children(func() {
		ui.Column().Style(grow, s.Gap(12)).Children(a.themeGallery)
		ui.Box().Style(s.Width(1), s.Background(line))
		ui.Column().Style(s.Width(326), s.NoShrink(true), s.Gap(12)).Children(a.wallpaperControls)
	})
}

func (a *App) themeGallery() {
	v := a.appearance
	family := choice(a, &a.choices.ThemeFamily)
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Text("主题库").Style(subhead)
		ui.Spacer()
		ui.Select(family, []string{"全部", "简约", "渐变", "柔和", "纸感", "夜色", "工作室", "个性"}).Label("主题分类").Style(s.Width(112), s.Height(30))
	})
	ui.DynamicOn(family.Get, func(filter string) {
		var tiles []*preset
		for i := range presets {
			if filter == "全部" || presets[i].family == filter {
				tiles = append(tiles, &presets[i])
			}
		}
		ui.ScrollView().Style(grow, s.Padding(2, 11, 4, 2), s.Gap(10)).Children(func() {
			for row := range slices.Chunk(tiles, 3) {
				ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
					for _, p := range row {
						a.themeTile(p)
					}
					for i := len(row); i < 3; i++ {
						ui.Box().Style(grow, s.Basis(0))
					}
				})
			}
		})
	})
	ui.Row().Style(before, s.Padding(11, 0, 0, 0), s.Gap(9), s.NoShrink(true)).Children(func() {
		ui.Text("强调色").Style(subhead)
		chip := ui.NewSignal(a.c.Theme().Accent)
		ui.Watch(func() s.Color {
			if color := v.accent.Get(); color.IsSet() {
				return color
			}
			return a.c.Theme().Accent
		}, func(c, _ s.Color) { chip.Set(c) })
		ui.ColorWell(chip).Label("自定义强调色").OnChange(func() {
			v.accent.Set(chip.Peek())
			a.applyTheme()
			a.saveAppearanceSoon()
		})
		ui.Text(func() string { return hexColor(chip.Get()) }).Style(caption, figures)
		ui.Spacer()
		action("rotate-ccw", "恢复主题色", ghost, func() {
			v.accent.Set(s.Color{})
			a.applyTheme()
			a.saveAppearanceSoon()
		}).Style(smallStyle).Disabled(func() bool { return !v.accent.Get().IsSet() })
	})
}

func (a *App) themeTile(p *preset) {
	v := a.appearance
	selected := func() bool { return v.preset.Get() == p }
	ui.Button("").Label(p.name).OnClick(func() {
		if v.preset.Peek() == p {
			return
		}
		v.preset.Set(p)
		v.accent.Set(s.Color{})
		a.applyTheme()
		a.saveAppearanceSoon()
	}).Style(grow, s.Basis(0), s.Height(96), s.Padding(5), s.Radius(9), border, s.Background(paper), s.Cursor(s.CursorPointer),
		s.Hover(s.BorderColor(muted)), s.When(selected, s.Background(tint), s.BorderColor(blue))).Children(func() {
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Box().Style(s.Height(55), s.Radius(5), s.Overflow(s.Clip), border).Draw(v.sample(p))
			ui.Row().Style(s.Height(24), s.Padding(0, 4), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Width(9), s.Height(9)).Draw(func(g *ui.Painter, b ui.Rect) {
					g.Fill(b, rgb(p.light.accent).Mix(rgb(p.dark.accent), v.frame.Peek().dark), 4.5)
				})
				ui.Text(p.name).Style(label, s.FontSize(12.5), s.When(selected, s.TextColor(blue), s.FontWeight(s.Semibold)))
				ui.Spacer()
				ui.Show(selected, func() { icon("check-check", 14).Style(s.TextColor(blue)) })
			})
		})
	})
}

// A miniature editor shows each preset in the active light or dark mode.
func (v *appearance) sample(p *preset) func(*ui.Painter, ui.Rect) {
	return func(g *ui.Painter, b ui.Rect) {
		dark := v.frame.Peek().dark
		mix := func(a, b uint32) s.Color { return rgb(a).Mix(rgb(b), dark) }
		panel, accent, text := mix(p.light.panel, p.dark.panel), mix(p.light.accent, p.dark.accent), mix(p.light.text, p.dark.text)
		w := p.wash(dark)
		if w.flat() {
			g.Fill(b, w.from, 5)
		} else {
			w.draw(g, b, 5)
		}
		box := func(x, y, w, h, r float32, color s.Color) {
			g.Fill(ui.Rect{X: b.X + x*b.W, Y: b.Y + y*b.H, W: w * b.W, H: h * b.H}, color, r)
		}
		box(0, 0, .25, 1, 0, panel)
		box(.04, .16, .17, .16, 2, accent)
		for i := range 3 {
			y := .43 + float32(i)*.16
			box(.05, y, .13, .055, 1, text.Alpha(.26))
		}
		box(.31, .17, .33, .075, 2, text.Alpha(.78))
		box(.74, .12, .2, .17, 2, accent)
		box(.30, .39, .65, .22, 2, accent.Alpha(.19))
		box(.34, .47, .38, .055, 1, text.Alpha(.62))
		box(.34, .74, .49, .055, 1, text.Alpha(.29))
	}
}
