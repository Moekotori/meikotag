package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var fullLayer = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))

func (a *App) background(preview bool) {
	v := a.appearance
	w := v.wall
	ui.DynamicOn(func()*preset{
        if w.active(){return nil}
        return v.preset.Get()
    }, func(p *preset) {
        if p==nil{return}
		if _, ok := gradients[p.id]; ok {
			ui.Box().IgnoreInput(true).Style(fullLayer).Draw(func(g *ui.Painter, b ui.Rect) { p.wash(g, b, 0) })
		}
	})
	ui.Show(w.active, func() {
        ratio := func() float32 {
			if !preview {
				return 1
			}
			return 304 / max(1, a.c.Size().Get().Width)
		}
		layer := ui.Box().IgnoreInput(true).Style(fullLayer,
			s.Opacity(func() float32 {
				return float32(w.options.Get().Opacity) / 100
			}),
			s.Blur(func() float32 { return float32(w.options.Get().Blur) * ratio() }))
		layer.Draw(func(g *ui.Painter, b ui.Rect) {
			img := w.image.Peek()
			if img == nil || b.W <= 0 || b.H <= 0 {
				return
			}
			options := w.options.Peek()
			g.Clip(b, 0, func() { drawWallpaper(g, b, img, options, ratio()) })
		})
		ui.Effect(func() {
			w.image.Get()
			w.options.Get()
			ratio()
			layer.Repaint()
        })
        ui.Box().IgnoreInput(true).Style(fullLayer,a.wallFill(wallScrim,paper))
        if preview {w.previewSurface()}
	})
}

func drawWallpaper(g *ui.Painter, b ui.Rect, img *ui.Bitmap, v wallpaperOptions, ratio float32) {
	iw, ih := img.Size()
	zoom := float32(v.Scale) / 100
	width, height := float32(iw), float32(ih)
	switch v.Fit {
	case "平铺":
		// Even a one-pixel texture has a bounded number of draws.
		factor := max(zoom*ratio, b.W/(32*width), b.H/(24*height))
		width *= factor
		height *= factor
		for y := float32(0); y < b.H; y += height {
			for x := float32(0); x < b.W; x += width {
				g.Image(img, ui.Rect{X: b.X + x, Y: b.Y + y, W: width, H: height}, ui.FillBox)
			}
		}
		shade(g, b, v.Brightness)
		return
	case "拉伸":
		width, height = b.W*zoom, b.H*zoom
	case "居中":
		width, height = width*zoom*ratio, height*zoom*ratio
	default:
		scale := max(b.W/width, b.H/height)
		if v.Fit == "适应" {
			scale = min(b.W/width, b.H/height)
		}
		width, height = width*scale*zoom, height*scale*zoom
	}
	dst := ui.Rect{X: b.X + (b.W-width)/2, Y: b.Y + (b.H-height)/2, W: width, H: height}
	g.Image(img, dst, ui.FillBox)
	shade(g, dst, v.Brightness)
}

func shade(g *ui.Painter, b ui.Rect, brightness int) {
	if brightness < 100 {
		g.Fill(b, rgb(0).Alpha(float32(100-brightness)/100), 0)
	}
	if brightness > 100 {
		g.Fill(b, rgb(0xffffff).Alpha(float32(brightness-100)/100), 0)
	}
}
