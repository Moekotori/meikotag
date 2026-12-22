// Package artwork downsizes covers without keeping a full RGBA copy.
package artwork

import (
	"bytes"
	_ "golang.org/x/image/webp"
	"image"
	"image/draw"
	_ "image/gif"
)

// Thumbnail is for WebP and first-frame GIF covers, after media.CoverInfo
// has checked dimensions. JPEG needs orientation handling and PNG already
// has a streaming path in MyGo.
func Thumbnail(data []byte, side int) *image.RGBA {
	if side < 1 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return downsample(src, side)
}

// downsample computes the same area averages of premultiplied sRGB as
// MyGo. A VP8 frame needs 1.5 bytes per pixel. Convert only the source
// rows that contribute to a single output row instead of expanding it
// into an additional 4 bytes per pixel for the entire image.
func downsample(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || side < 1 {
		return nil
	}
	edge := max(sw, sh)
	side = min(edge, side)
	w, h := max(1, sw*side/edge), max(1, sh*side/edge)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if edge == side {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		return dst
	}
	stripe := image.NewRGBA(image.Rect(0, 0, sw, (sh+h-1)/h))
	for y := range h {
		y0, y1 := y*sh/h, (y+1)*sh/h
		draw.Draw(stripe, image.Rect(0, 0, sw, y1-y0), src, image.Pt(b.Min.X, b.Min.Y+y0), draw.Src)
		for x := range w {
			x0, x1 := x*sw/w, (x+1)*sw/w
			var r, g, bl, a int
			for j := 0; j < y1-y0; j++ {
				off := j * stripe.Stride
				row := stripe.Pix[off+x0*4 : off+x1*4]
				for i := 0; i < len(row); i += 4 {
					pix := row[i : i+4]
					r += int(pix[0])
					g += int(pix[1])
					bl += int(pix[2])
					a += int(pix[3])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			off := y*dst.Stride + x*4
			pixel := dst.Pix[off : off+4]
			pixel[0], pixel[1] = byte((r+n/2)/n), byte((g+n/2)/n)
			pixel[2], pixel[3] = byte((bl+n/2)/n), byte((a+n/2)/n)
		}
	}
	return dst
}
