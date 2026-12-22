package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ECHO app_wallpaper::Surface. Only the backing colors are translucent.
// A common scrim is composited once, never once per nested container.
type wallPart int

const (
	wallScrim wallPart = iota
	wallPage
	wallTitle
	wallSidebar
	wallPlayer
	wallPanel
	wallBorder
	wallParts
)

type wallSurface struct {
	active bool
	alpha  [wallParts]float32
}

func (v wallpaperOptions) surface() wallSurface {
	u := float32(v.UIOpacity) / 100
	if v.Protect {
		u = max(.36, u)
	}
	out := wallSurface{active: true}
	alpha := &out.alpha
	if v.Unified {
		alpha[wallScrim] = u
		alpha[wallPanel] = u * .28
		if v.Protect {
			alpha[wallSidebar] = u
			alpha[wallPlayer] = u
		}
	} else {
		alpha[wallPage] = u * .62
		alpha[wallSidebar] = u * .68
		alpha[wallPlayer] = u * .78
		alpha[wallPanel] = u * .54
		alpha[wallBorder] = u * .20
		if !v.Protect {
			alpha[wallTitle] = u * .74
		}
	}
	if v.Protect {
		alpha[wallSidebar] = max(.52, 1-(1-alpha[wallSidebar])*.7)
	}
	return out
}

func (a *App) wallSurface() wallSurface {
	w := a.appearance.wall
	if w.image.Get() == nil || !w.options.Get().Enabled {
		return wallSurface{}
	}
	prefs := a.c.Preferences()
	if prefs.HighContrast || prefs.ReduceTransparency {
		return wallSurface{}
	}
	return w.options.Get().surface()
}

func (w *wallpaper) active() bool { return w.surface.Get().active }

func (a *App) wallFill(part wallPart, base s.Color) s.Attr {
	return s.Background(func() s.Color {
		surface := a.appearance.wall.surface.Get()
		if surface.active {
			return base.Alpha(surface.alpha[part])
		}
		switch part {
		case wallPage, wallTitle, wallScrim:
			return s.Transparent
		case wallSidebar, wallPlayer:
			if _, ok := gradients[a.appearance.preset.Get().id]; ok {
				return base.Alpha(.52)
			}
		}
		return base
	})
}

func (a *App) wallBorder() s.Attr {
	return s.BorderColor(func() s.Color {
		surface := a.appearance.wall.surface.Get()
		if !surface.active {
			return line
		}
		return line.Alpha(surface.alpha[wallBorder])
	})
}

func (a *App) rowFill(on func() bool, normal, overlay s.Color) s.Attr {
	plain, translucent := s.Background(normal), s.Background(overlay)
	return s.Dynamic(func() s.Attr {
		if !on() {
			return s.Attr{}
		}
		if a.appearance.wall.active() {
			return translucent
		}
		return plain
	})
}

// The small preview uses the same surface coefficients as the workspace.
func (w *wallpaper) previewSurface() {
	el := ui.Box().IgnoreInput(true).Style(fullLayer).Draw(func(g *ui.Painter, b ui.Rect) {
		surface := w.surface.Get()
		if !surface.active {
			return
		}
		fill := func(part wallPart, color s.Color, x, y, width, height float32) {
			g.Fill(ui.Rect{X: b.X + x*b.W, Y: b.Y + y*b.H, W: width * b.W, H: height * b.H}, color.Alpha(surface.alpha[part]), 0)
		}
		fill(wallTitle, paper, 0, 0, 1, .1)
		fill(wallSidebar, mist, 0, .1, .18, .74)
		fill(wallPage, paper, .18, .1, .82, .74)
		fill(wallPlayer, soft, 0, .84, 1, .16)
	})
	ui.Effect(func() { w.surface.Get(); el.Repaint() })
}
