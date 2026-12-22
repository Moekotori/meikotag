package artwork

import (
	"context"
	"image"
	"image/draw"
)

// scaleArea averages the exact overlap of each source pixel with each
// destination pixel. The source is never enlarged. Keep only one source
// scanline and one row of weighted sums, including premultiplied alpha.
func scaleArea(ctx context.Context, dst *image.RGBA, src image.Image, box image.Rectangle, white bool) error {
	sw, sh := box.Dx(), box.Dy()
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	line := image.NewRGBA(image.Rect(0, 0, sw, 1))
	row := make([][4]int64, w)
	weight := int64(sw) * int64(sh)
	last := -1
	for y := range h {
		if err := ctx.Err(); err != nil {
			return err
		}
		clear(row)
		top, bottom := y*sh, (y+1)*sh
		for sy := top / h; sy*h < bottom; sy++ {
			if sy != last {
				draw.Draw(line, line.Bounds(), src, box.Min.Add(image.Pt(0, sy)), draw.Src)
				last = sy
			}
			dy := min(bottom, (sy+1)*h) - max(top, sy*h)
			for x := range w {
				left, right := x*sw, (x+1)*sw
				for sx := left / w; sx*w < right; sx++ {
					dx := min(right, (sx+1)*w) - max(left, sx*w)
					area := int64(dx) * int64(dy)
					pixel := line.Pix[sx*4 : sx*4+4]
					for ch := range 4 {
						row[x][ch] += area * int64(pixel[ch])
					}
				}
			}
		}
		for x, sum := range row {
			if white {
				matte := 255*weight - sum[3]
				for ch := range 4 {
					sum[ch] += matte
				}
			}
			off := y*dst.Stride + x*4
			for ch := range 4 {
				dst.Pix[off+ch] = byte((sum[ch] + weight/2) / weight)
			}
		}
	}
	return nil
}
