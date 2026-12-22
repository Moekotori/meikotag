package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ECHO's app_wallpaper::EFFECTS adjust the UI backing independently
// of the image opacity. Only "全透明" also turns off visual protection.
type wallEffect struct {
	name                               string
	scale, blur, brightness, uiOpacity int
	unified                            bool
}

var wallEffects = []wallEffect{
	{"清晰自然", 100, 0, 92, 76, true},
	{"柔和", 106, 8, 84, 70, true},
	{"沉浸", 102, 2, 90, 56, true},
	{"通透", 100, 0, 106, 64, true},
	{"鲜活高亮", 104, 0, 118, 30, true},
	{"梦境柔光", 110, 14, 112, 45, true},
	{"氛围", 108, 4, 72, 48, true},
	{"暗夜黑金", 105, 1, 52, 60, false},
	{"舞台聚光", 114, 0, 82, 20, false},
	{"专注", 112, 16, 78, 82, true},
	{"全透明", 100, 0, 100, 0, true},
}

func (e wallEffect) apply(v *wallpaperOptions) {
	v.Scale, v.Blur, v.Brightness = e.scale, e.blur, e.brightness
	v.UIOpacity, v.Unified = e.uiOpacity, e.unified
	if e.uiOpacity == 0 {
		v.Protect = false
	}
}

func (v wallpaperOptions) effectName() string {
	for _, e := range wallEffects {
		candidate := v
		e.apply(&candidate)
		if candidate == v {
			return e.name
		}
	}
	return "自定义调节"
}

func (a *App) effectPicker() {
	w := a.appearance.wall
	names := make([]string, len(wallEffects))
	for i, e := range wallEffects {
		names[i] = e.name
	}
	current := ui.NewSignal(w.options.Peek().effectName())
	ui.Watch(func() string { return w.options.Get().effectName() }, func(name, _ string) { current.Set(name) })
	ui.Select(current, names).Label("效果预设").Style(s.Width(135), s.MinWidth(0), s.Height(30)).OnChange(func() {
		for _, e := range wallEffects {
			if e.name == current.Peek() {
				v := w.options.Peek()
				e.apply(&v)
				w.options.Set(v)
				a.savePrefs()
				break
			}
		}
	})
}

func (a *App) wallBlendSwitch(name, tip string, field func(*wallpaperOptions) *bool) {
	w := a.appearance.wall
	read := func() bool { v := w.options.Get(); return *field(&v) }
	enabled := ui.NewSignal(ui.Untrack(read))
	ui.Watch(read, func(v, _ bool) { enabled.Set(v) })
	ui.Switch(enabled, name).Tooltip(tip).OnChange(func() {
		v := w.options.Peek()
		*field(&v) = enabled.Peek()
		w.options.Set(v)
		a.savePrefs()
	})
}
