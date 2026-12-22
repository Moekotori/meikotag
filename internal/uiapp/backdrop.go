package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var fullLayer = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))

func (a *App) background(preview bool) {
	v := a.appearance
	w := v.wall
	ui.DynamicOn(func() *preset {
		if w.active() {
			return nil
		}
		return v.preset.Get()
	}, func(p *preset) {
		if p == nil {
			return
		}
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
		layer := ui.Box().IgnoreInput(true).Style(fullLayer)
		var source *ui.Bitmap
		var paint wallPaint
		_, native := any((*ui.Bitmap)(nil)).(wallBitmap)
		if !native {
			layer.Style(s.Blur(func() float32 { return float32(w.options.Get().Blur) * ratio() }))
		}
		layer.Draw(func(g *ui.Painter, b ui.Rect) {
			img, options := w.image.Peek(), w.options.Peek()
			if img == nil || b.W <= 0 || b.H <= 0 {
				return
			}
			if native && source != img {
				source = img
				paint = any(img).(wallBitmap).MeikoWallpaper()
			}
			if options.Opacity == 0 {
				return
			}
			g.Clip(b, 0, func() { drawWallpaper(g, b, img, options, ratio(), paint) })
		})
		type layout struct {
			image   *ui.Bitmap
			options wallpaperOptions
			ratio   float32
		}
		ui.Watch(func() layout {
			return layout{w.image.Get(), w.options.Get(), ratio()}
		}, func(_, _ layout) { layer.Repaint() })
		if preview {
			w.previewSurface()
		}
	})
}

// Standard Go builds keep the framework's layer-based fallback.
type wallPaint = func(*ui.Painter, ui.Rect, float32, float32, s.Color)

type wallBitmap interface {
	MeikoWallpaper() wallPaint
}

func drawWallpaper(g *ui.Painter, b ui.Rect, img *ui.Bitmap, v wallpaperOptions, ratio float32, paint wallPaint) {
	var opacity float32
	shade := rgb(0)
	amount := float32(100-v.Brightness) / 100
	if amount < 0 {
		shade, amount = rgb(0xffffff), -amount
	}
	o := float32(v.Opacity) / 100
	u := v.surface().alpha[wallScrim]
	if u >= 1 {
		return
	}
	// Moving group opacity into the two source-over operations
	// preserves even translucent PNG pixels. Both canvases start on paper.
	if o*amount < 1 {
		opacity = o * (1 - amount) / (1 - o*amount)
	}
	mask := g.Theme().Background.Alpha(u).Over(shade.Alpha(o * amount))
	draw := func(dst ui.Rect) {
		if paint != nil {
			paint(g, dst, float32(v.Blur)*ratio, opacity, mask)
		} else {
			if opacity >= 1 {
				g.Image(img, dst, ui.FillBox)
			} else if opacity > 0 {
				g.ImageRegion(img, ui.Rect{}, dst, ui.ImageOptions{Tint: rgb(0xffffff).Alpha(opacity)})
			}
			g.Fill(dst, mask, 0)
		}
	}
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
				draw(ui.Rect{X: b.X + x, Y: b.Y + y, W: width, H: height})
			}
		}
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
	draw(dst)
}
