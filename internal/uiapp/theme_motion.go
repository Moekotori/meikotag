package uiapp

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const themeDuration = 180 * time.Millisecond

// The window owns the final theme (including system changes). Only the
// displayed palette moves, without reapplying preferences or rebuilding views.
type themeFrame struct {
	theme *ui.Theme
	dark  float32
	wash  themeWash
}

func (v *appearance) followTheme(c *ui.Context) {
	v.frame = ui.NewSignal(themeFrame{})
	ui.Watch(c.Theme, func(target, previous *ui.Theme) {
		var dark float32
		if target.Dark {
			dark = 1
		}
		to := themeFrame{target, dark, v.preset.Peek().wash(dark)}
		from := v.frame.Peek()
		if previous == nil {
			v.frame.Set(to)
			return
		}
		// End MyGo's individual button fades so they don't race the
		// common palette. Keep continuous color-picker input direct.
		c.DisableAnimations()
		if c.Preferences().ReduceMotion || (from.dark == dark && v.accent.Peek().IsSet()) ||
			(*from.theme == *target && from.wash == to.wash) {
			v.frame.Set(to)
			return
		}
		// Watch disposes the previous loop on a new choice. Start from
		// the last frame actually shown, including a half-finished fade.
		start := c.Now()
		ui.OnFrame(func(f ui.Frame) bool {
			x := float32(f.Now.Sub(start)) / float32(themeDuration)
			if x >= 1 || c.Preferences().ReduceMotion {
				v.frame.Set(to)
				return false
			}
			t := x * x * (3 - 2*x)
			shade := from.dark + (dark-from.dark)*t
			v.frame.Set(themeFrame{
				theme: blendTheme(from.theme, target, t, shade),
				dark:  shade,
				wash:  from.wash.mix(to.wash, t),
			})
			return true
		})
	})
}

func blendTheme(a, b *ui.Theme, t, shade float32) *ui.Theme {
	out := *b
	out.Dark = shade >= .5
	out.Background = a.Background.Mix(b.Background, t)
	out.Surface = a.Surface.Mix(b.Surface, t)
	out.SurfaceHover = a.SurfaceHover.Mix(b.SurfaceHover, t)
	out.SurfacePressed = a.SurfacePressed.Mix(b.SurfacePressed, t)
	out.Border = a.Border.Mix(b.Border, t)
	out.BorderStrong = a.BorderStrong.Mix(b.BorderStrong, t)
	// Spend less of a light/dark reversal with text close to the page
	// brightness. Keep same-mode changes on the palette's normal curve.
	foreground := t
	if a.Dark != b.Dark {
		foreground = ui.EaseInOut(t)
	}
	out.Text = a.Text.Mix(b.Text, foreground)
	out.TextMuted = a.TextMuted.Mix(b.TextMuted, foreground)
	out.Accent = a.Accent.Mix(b.Accent, t)
	out.AccentHover = a.AccentHover.Mix(b.AccentHover, t)
	out.AccentPressed = a.AccentPressed.Mix(b.AccentPressed, t)
	out.AccentText = a.AccentText.Mix(b.AccentText, t)
	out.InactiveAccent = out.Accent
	out.Danger = a.Danger.Mix(b.Danger, t)
	out.Warning = a.Warning.Mix(b.Warning, t)
	out.Success = a.Success.Mix(b.Success, t)
	out.Selection = a.Selection.Mix(b.Selection, t)
	out.Focus = a.Focus.Mix(b.Focus, foreground)
	out.Scrollbar = a.Scrollbar.Mix(b.Scrollbar, t)
	return &out
}
