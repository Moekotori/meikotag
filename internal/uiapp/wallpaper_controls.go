package uiapp

import (
	"path/filepath"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) chooseWallpaper() {
	path := a.chooseFile("选择背景图片", []string{"jpg", "jpeg", "png", "webp", "gif"})
	if path != "" {
		a.loadWallpaper(path)
	}
}

func (a *App) wallpaperControls() {
	w := a.appearance.wall
	hasPath := func() bool { return w.options.Get().Path != "" }
	ui.Row().Style(s.Height(30), s.NoShrink(true), s.Gap(6)).Children(func() {
		ui.Text("自定义背景").Style(subhead)
		ui.Spacer()
		ui.Show(w.loading, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) })
		ui.Show(hasPath, func() {
			enabled := ui.NewSignal(w.options.Peek().Enabled)
			ui.Watch(func() bool { return w.options.Get().Enabled }, func(v, _ bool) { enabled.Set(v) })
			ui.Switch(enabled, "显示背景").OnChange(func() {
				v := w.options.Peek()
				v.Enabled = enabled.Peek()
				w.options.Set(v)
				if !v.Enabled {
					w.stop()
					w.image.Set(nil)
				} else {
					a.restoreWallpaper()
				}
				a.savePrefs()
			})
		})
	})
	compact := func() bool { return a.c.Size().Get().Height < 740 }
	ui.ScrollView().Style(grow, s.Gap(8), s.When(compact, s.Gap(5)), s.Padding(2, 10, 6, 2)).Children(func() {
		ui.Box().Style(s.Height(119), s.When(compact, s.Height(72)), s.NoShrink(true), s.Background(paper), border, s.Radius(8), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(func() bool { return w.image.Get() != nil }, func() { a.background(true) }, func() {
				ui.Column().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					icon("image", 30).Style(s.TextColor(muted))
					ui.Text(func() string {
						v := w.options.Get()
						switch {
						case w.loading.Get():
							return "正在加载图片…"
						case v.Path == "":
							return "JPG、PNG、WebP 或 GIF · 最大 20 MiB"
						case !v.Enabled:
							return "已隐藏背景"
						default:
							return "图片不可用，请重新选择"
						}
					}).Style(caption, s.FontSize(12))
				})
			})
		})
		ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			action("folder-open", "选择图片", gentle, a.chooseWallpaper).Style(smallStyle)
			ui.Show(hasPath, func() {
				ui.Text(func() string { return filepath.Base(w.options.Get().Path) }).Style(grow, caption)
				tool("trash-2", "移除背景", a.removeWallpaper)
			}, func() {
				ui.Spacer()
				ui.Text("使用本地图片").Style(caption)
			})
		})
		ui.Box().Style(rule)
		ui.Row().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
			for _, fit := range fits {
				action("", fit, ghost, func() {
					v := w.options.Peek()
					v.Fit = fit
					w.options.Set(v)
					a.savePrefs()
				}).Style(smallStyle, grow, s.Basis(0), s.Padding(0), s.When(func() bool { return w.options.Get().Fit == fit }, s.Background(tint), s.TextColor(blue)))
			}
		})
		ui.Row().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
			a.effectPicker()
			ui.Spacer()
			action("rotate-ccw", "重置背景参数", ghost, func() {
				v := defaultWall()
				v.Path, v.Enabled = w.options.Peek().Path, w.options.Peek().Enabled
				w.options.Set(v)
				a.savePrefs()
			}).Style(smallStyle)
		})
		a.wallSlider("缩放", "%", 25, 200, func(v *wallpaperOptions) *int { return &v.Scale })
		a.wallSlider("模糊", " px", 0, 32, func(v *wallpaperOptions) *int { return &v.Blur })
		a.wallSlider("亮度", "%", 0, 150, func(v *wallpaperOptions) *int { return &v.Brightness })
		a.wallSlider("壁纸透明度", "%", 0, 100, func(v *wallpaperOptions) *int { return &v.Opacity })
		a.wallSlider("UI 透明度", "%", 0, 100, func(v *wallpaperOptions) *int { return &v.UIOpacity })
		ui.Row().Style(s.NoShrink(true), s.Height(30)).Children(func() {
			a.wallBlendSwitch("可视化保护", "保留侧栏和文字底色，背景过亮时也能看清。", func(v *wallpaperOptions) *bool { return &v.Protect })
			ui.Spacer()
			a.wallBlendSwitch("统一透明度", "整个界面共用一层透明度。", func(v *wallpaperOptions) *bool { return &v.Unified })
		})
	})
}

func (a *App) wallSlider(name, unit string, lo, hi float64, field func(*wallpaperOptions) *int) {
	w := a.appearance.wall
	read := func() int { v := w.options.Get(); return *field(&v) }
	value := ui.NewSignal(float64(ui.Untrack(read)))
	ui.Watch(read, func(n, _ int) { value.Set(float64(n)) })
	ui.Row().Style(s.Gap(9), s.Height(24), s.NoShrink(true)).Children(func() {
		ui.Text(name).Style(label, s.FontSize(13), s.Width(84))
		ui.StepSlider(value, lo, hi, 1).Label("调节" + name).Style(grow).OnChange(func() {
			v := w.options.Peek()
			*field(&v) = int(value.Peek())
			w.options.Set(v)
			a.saveAppearanceSoon()
		})
		ui.Text(func() string { return strconv.Itoa(read()) + unit }).Style(caption, figures, s.Width(44), s.TextAlign(s.End))
	})
}
