package uiapp

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Each window owns its choices. Palette tokens in existing elements resolve
// at paint time, so changing colors never rebuilds the editor or its undo stack.
type appearance struct {
	mode    *ui.Signal[string]
	preset  *ui.Signal[*preset]
	accent  *ui.Signal[s.Color]
	wall    *wallpaper
	pending func()
}

func newAppearance(pref func(string) string) *appearance {
	mode := pref("theme")
	if mode != "system" && mode != "dark" {
		mode = "light"
	}
	id := pref("themePreset")
	selected := &presets[0]
	for i := range presets {
		if presets[i].id == id {
			selected = &presets[i]
			break
		}
	}
	color, _ := s.ParseHex(pref("themeAccent"))
	return &appearance{mode: ui.NewSignal(mode), preset: ui.NewSignal(selected), accent: ui.NewSignal(color), wall: newWallpaper(pref("wallpaper"))}
}

func hexColor(c s.Color) string {
	if !c.IsSet() {
		return ""
	}
	if c.A != 255 {
		return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
	}
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// Coalesce changes from sliders and the color well. Shutdown flushes the
// last position through the same serialized preference writer.
func (a *App) saveAppearanceSoon() {
	v := a.appearance
	if v.pending != nil {
		v.pending()
	}
	v.pending = a.c.After(250*time.Millisecond, a.savePrefs)
}

func rgb(v uint32) s.Color { return s.RGB(byte(v>>16), byte(v>>8), byte(v)) }

func luminance(c s.Color) float64 {
	linear := func(v byte) float64 {
		n := float64(v) / 255
		if n <= .04045 {
			return n / 12.92
		}
		return math.Pow((n+.055)/1.055, 2.4)
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}

func contrast(a, b s.Color) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

func (p *preset) colors(dark bool) tone {
	if dark {
		return p.dark
	}
	return p.light
}

func (p *preset) theme(dark bool, override s.Color) *ui.Theme {
	c := p.colors(dark)
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Font = "Outfit, MiSans VF, MiSans, Noto Sans SC, Microsoft YaHei UI, PingFang SC, Noto Sans CJK SC, Segoe UI"
	t.Radius = 6
	t.FontSize = 14
	t.FocusRingWidth = 1
	t.FocusRingOffset = 1
	t.ScrollbarWidth = 8
	t.Background, t.Surface = rgb(c.page), rgb(c.panel)
	t.Text, t.TextMuted = rgb(c.text), rgb(c.muted)
	t.Accent, t.Focus = rgb(c.accent), rgb(c.link)
	if override.IsSet() {
		// The picker opacity blends the custom color with the preset.
		t.Accent = override.Over(t.Accent)
		t.Focus = override.Over(t.Focus)
	}
	// The selected color itself stays intact. Labels on it and accent-colored
	// text on pale surfaces need different contrast, especially for pastels.
	black, white := rgb(0), rgb(0xffffff)
	t.AccentText = white
	if contrast(black, t.Accent) > contrast(white, t.Accent) {
		t.AccentText = black
	}
	away := black
	if t.AccentText == black {
		away = white
	}
	t.AccentHover = t.Accent.Mix(away, .09)
	t.AccentPressed = t.Accent.Mix(away, .18)
	t.SurfaceHover = t.Surface.Mix(t.Text, .065)
	t.SurfacePressed = t.Background.Mix(t.Accent, .16)
	if contrast(t.Accent, t.Background) < 1.5 {
		t.SurfacePressed = t.Background.Mix(t.Text, .13)
	}
	for range 20 {
		if contrast(t.Focus, t.SurfacePressed) >= 4.5 && contrast(t.Focus, t.Background) >= 4.5 {
			break
		}
		t.Focus = t.Focus.Mix(t.Text, .15)
	}
	t.Border = t.Background.Mix(t.Text, .11)
	t.BorderStrong = t.Background.Mix(t.Text, .21)
	t.Selection = t.Focus.Alpha(.24)
	t.InactiveAccent = t.Accent
	return t
}

func (a *App) applyTheme() {
	registerType()
	v := a.appearance
	p, custom := v.preset.Peek(), v.accent.Peek()
	switch v.mode.Peek() {
	case "dark":
		a.c.SetTheme(p.theme(true, custom))
	case "system":
		a.c.SetThemes(p.theme(false, custom), p.theme(true, custom))
	default:
		a.c.SetTheme(p.theme(false, custom))
	}
	a.c.SetMenuPresentation(ui.PopoverMenus)
}

func (p *preset) wash(painter *ui.Painter, b ui.Rect, radius float32) {
	g, ok := gradients[p.id]
	if !ok {
		return
	}
	colors := g.colors[0]
	if painter.Theme().Dark {
		colors = g.colors[1]
	}
	painter.FillGradient(b, ui.LinearGradient{From: rgb(colors[0]), To: rgb(colors[1]), Angle: g.angle}, radius)
	painter.FillGradient(b, ui.LinearGradient{From: rgb(colors[2]).Alpha(.8), To: rgb(colors[2]).Alpha(0), Angle: g.angle + 90}, radius)
}
