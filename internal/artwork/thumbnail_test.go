package artwork

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"
)

func TestThumbnailPixels(t *testing.T) {
	raw, err := os.ReadFile("../uiapp/assets/sleeve.webp")
	if err != nil {
		t.Fatal(err)
	}
	cover, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	verifyAverage(t, cover, Thumbnail(raw, 192))
	for _, b := range []image.Rectangle{image.Rect(3, 5, 104, 162), image.Rect(0, 0, 1, 251), image.Rect(8, 7, 174, 8), image.Rect(0, 0, 15, 15)} {
		transparent := image.NewNRGBA(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				transparent.SetNRGBA(x, y, color.NRGBA{byte(x * 17), byte(y * 19), byte(x + y), byte(x * y)})
			}
		}
		verifyAverage(t, transparent, downsample(transparent, 17))
	}
	if Thumbnail(raw[:12], 128) != nil {
		t.Fatal("invalid WebP accepted")
	}
}

// Compare all channels with a full-frame conversion followed by MyGo's
// rectangular mean. Include non-square pixels at the right/bottom edges.
func verifyAverage(t *testing.T, src image.Image, got *image.RGBA) {
	t.Helper()
	b := src.Bounds()
	full := image.NewRGBA(b.Sub(b.Min))
	draw.Draw(full, full.Bounds(), src, b.Min, draw.Src)
	sw, sh, w, h := b.Dx(), b.Dy(), got.Rect.Dx(), got.Rect.Dy()
	for y := range h {
		for x := range w {
			var sum [4]int
			n := 0
			for j := y * sh / h; j < (y+1)*sh/h; j++ {
				for i := x * sw / w; i < (x+1)*sw/w; i++ {
					for k := range 4 {
						sum[k] += int(full.Pix[j*full.Stride+4*i+k])
					}
					n++
				}
			}
			for k, s := range sum {
				if int(got.Pix[y*got.Stride+x*4+k]) != (s+n/2)/n {
					t.Fatalf("different pixel (%d,%d), channel %d", x, y, k)
				}
			}
		}
	}
}
