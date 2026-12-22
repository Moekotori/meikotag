//go:build windows && cgo

package artwork

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

func TestScaleJPEG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.RGBA{220, 120, 20, 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, nil); err != nil {
		t.Fatal(err)
	}
	thumb := JPEG(b.Bytes(), 1200, 800, 96)
	if thumb == nil || thumb.Bounds() != image.Rect(0, 0, 96, 64) {
		t.Fatal("bad WIC result")
	}
	p := thumb.RGBAAt(43, 37)
	if p.R < 215 || p.G < 115 || p.G > 125 || p.B > 25 || p.A != 255 {
		t.Fatal(p)
	}
	if JPEG(b.Bytes(), 1199, 800, 96) != nil || JPEG(b.Bytes()[:18], 1200, 800, 96) != nil || JPEG(append(b.Bytes(), []byte("Exif\x00\x00")...), 1200, 800, 96) != nil {
		t.Fatal("missing fallback")
	}
}

func TestJPEGOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 124, 68))
	for y := range 68 {
		for x := range 124 {
			src.SetRGBA(x, y, color.RGBA{byte(x * 2), byte(y * 3), byte(x + y), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, nil); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	basic := JPEG(data, 124, 68, 62)
	corners := func(v *image.RGBA) [4]color.RGBA {
		w, h := v.Rect.Dx()-1, v.Rect.Dy()-1
		return [4]color.RGBA{v.RGBAAt(0, 0), v.RGBAAt(w, 0), v.RGBAAt(0, h), v.RGBAAt(w, h)}
	}
	initial := corners(basic)
	orders := [][4]int{{0, 1, 2, 3}, {1, 0, 3, 2}, {3, 2, 1, 0}, {2, 3, 0, 1}, {0, 2, 1, 3}, {2, 0, 3, 1}, {3, 1, 2, 0}, {1, 3, 0, 2}}
	for i, want := range orders {
		exif := []byte("\xff\xe1\x00\x22Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00")
		exif[28] = byte(i + 1)
		raw := bytes.Join([][]byte{data[:2], exif, data[2:]}, nil)
		got := JPEG(raw, 124, 68, 62)
		w, h := 62, 34
		if i >= 4 {
			w, h = h, w
		}
		if got == nil || got.Rect != image.Rect(0, 0, w, h) {
			t.Fatalf("orientation %d size", i+1)
		}
		for k, p := range corners(got) {
			if p != initial[want[k]] {
				t.Fatalf("orientation %d corner %d", i+1, k)
			}
		}
	}
}
