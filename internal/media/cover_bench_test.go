package media

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Use a deterministic, uncompressed 3 MiB PNG. LoadCover validates the
// image header here, and thumbnail work is deliberately outside the test.
func BenchmarkLoadCover(b *testing.B) {
	path := filepath.Join(b.TempDir(), "album.png")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	err = enc.Encode(f, img)
	if closeErr := f.Close(); closeErr != nil {
		b.Fatal(closeErr)
	}
	if err != nil {
		b.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(fi.Size())
	b.ReportAllocs()
	for b.Loop() {
		data, err := LoadCover(path)
		if err != nil || int64(len(data)) != fi.Size() {
			b.Fatal(len(data), err)
		}
	}
}
