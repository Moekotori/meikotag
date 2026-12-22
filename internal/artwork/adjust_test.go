package artwork

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/draw"
)

func TestAdjustArtwork(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 160, 80))
	for y := range 80 {
		for x := 40; x < 120; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	keep, err := Adjust(t.Context(), raw, Adjustments{Longest: 200}, 20<<20)
	if err != nil || &keep[0] != &raw[0] {
		t.Fatal("unnecessary re-encode", err)
	}
	for _, tc := range []struct {
		o      Adjustments
		w, h   int
		format string
	}{
		{Adjustments{Longest: 40}, 40, 20, "png"},
		{Adjustments{Square: true, Longest: 32}, 32, 32, "png"},
		{Adjustments{Format: "jpeg", Quality: 90}, 160, 80, "jpeg"},
	} {
		out, err := Adjust(t.Context(), raw, tc.o, 20<<20)
		if err != nil {
			t.Fatal(err)
		}
		img, kind, err := image.Decode(bytes.NewReader(out))
		if err != nil || kind != tc.format || img.Bounds().Dx() != tc.w || img.Bounds().Dy() != tc.h {
			t.Fatal(tc, err)
		}
		r, g, b, alpha := img.At(1, 1).RGBA()
		if tc.o.Square && r < 30000 {
			t.Fatal("crop not centered")
		}
		if kind == "jpeg" && min(r, g, b) < 60000 {
			t.Fatal("alpha not matted to white")
		}
		if kind == "png" && !tc.o.Square && alpha != 0 {
			t.Fatal("PNG lost alpha")
		}
	}
	if _, err = Adjust(t.Context(), raw, Adjustments{Format: "jpeg"}, len(raw)); err == nil {
		t.Fatal("ignored output limit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = Adjust(ctx, raw, Adjustments{}, 20<<20); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestAreaResize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 5, 5))
	// The first of the two output columns contains 2/3 red and 1/3
	// transparent. The transparent column is shared by both sides.
	for y := 1; y < 4; y++ {
		src.SetRGBA(1, y, color.RGBA{R: 255, A: 255})
		src.SetRGBA(3, y, color.RGBA{B: 255, A: 255})
	}
	dst := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for _, white := range []bool{false, true} {
		if err := scaleArea(t.Context(), dst, src, image.Rect(1, 1, 4, 4), white); err != nil {
			t.Fatal(err)
		}
		m := uint8(0)
		if white {
			m = 85
		}
		if dst.RGBAAt(0, 1) != (color.RGBA{170 + m, m, m, 170 + m}) || dst.RGBAAt(1, 0) != (color.RGBA{m, m, 170 + m, 170 + m}) {
			t.Fatal(dst.Pix)
		}
	}
}
func BenchmarkCoverResize(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	dst := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	b.Run("kernel", func(b *testing.B) {
		for range b.N {
			draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		}
	})
	b.Run("area", func(b *testing.B) {
		for range b.N {
			if err := scaleArea(b.Context(), dst, src, src.Bounds(), false); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestAdjustedEXIF(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 20)), nil); err != nil {
		t.Fatal(err)
	}
	meta := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	raw := bytes.Join([][]byte{buf.Bytes()[:2], {255, 225, 0, byte(len(meta) + 2)}, meta, buf.Bytes()[2:]}, nil)
	out, err := Adjust(t.Context(), raw, Adjustments{Format: "png", Longest: 20}, 20<<20)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || c.Width != 10 || c.Height != 20 {
		t.Fatal(c, err)
	}
}
