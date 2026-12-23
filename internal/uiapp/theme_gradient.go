package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A flat page is a gradient with three identical stops. This also lets
// transitions to and from a flat page keep the gradient's orientation.
type themeWash struct {
	angle               float32
	from, to, highlight s.Color
}

func (p *preset) wash(dark float32) themeWash {
	g, ok := gradients[p.id]
	if !ok {
		page := rgb(p.light.page).Mix(rgb(p.dark.page), dark)
		return themeWash{0, page, page, page}
	}
	stop := func(i int) s.Color { return rgb(g.colors[0][i]).Mix(rgb(g.colors[1][i]), dark) }
	return themeWash{g.angle, stop(0), stop(1), stop(2)}
}

func (w themeWash) flat() bool { return w.from == w.to && w.to == w.highlight }

func (w themeWash) mix(next themeWash, t float32) themeWash {
	if w.flat() {
		w.angle = next.angle
	} else if next.flat() {
		next.angle = w.angle
	}
	return themeWash{
		w.angle + (next.angle-w.angle)*t,
		w.from.Mix(next.from, t), w.to.Mix(next.to, t), w.highlight.Mix(next.highlight, t),
	}
}

func (w themeWash) draw(g *ui.Painter, b ui.Rect, radius float32) {
	g.FillGradient(b, ui.LinearGradient{From: w.from, To: w.to, Angle: w.angle}, radius)
	g.FillGradient(b, ui.LinearGradient{From: w.highlight.Alpha(.8), To: w.highlight.Alpha(0), Angle: w.angle + 90}, radius)
}

// Both gradients span the entire window. Compose them once at a bounded
// resolution and let the renderer interpolate the slowly varying colors.
func (v *appearance) gradientLayer() {
	var canvas *ui.Canvas
	var cw, ch int
	var last themeWash
	ui.Box().IgnoreInput(true).Style(fullLayer).Draw(func(g *ui.Painter, b ui.Rect) {
		w := v.frame.Peek().wash
		if w.flat() || b.W <= 0 || b.H <= 0 {
			return
		}
		scale := 128 / max(b.W, b.H)
		width, height := max(1, int(b.W*scale+.5)), max(1, int(b.H*scale+.5))
		if width != cw || height != ch {
			cw, ch = width, height
			canvas = ui.NewCanvas(width, height)
			last = themeWash{}
		}
		if last != w {
			canvas.Draw(g, func(p *ui.Painter) {
				w.draw(p, ui.Rect{W: float32(width), H: float32(height)}, 0)
			})
			last = w
		}
		g.Image(canvas.Bitmap(), b, ui.FillBox)
	})
}
