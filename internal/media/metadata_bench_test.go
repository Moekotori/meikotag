package media

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the large, unchanged fields in every timed iteration. Fixture
// construction and the initial read are outside the measurements.
func metadataSample(b *testing.B, ext string) Record {
	b.Helper()
	path := filepath.Join(b.TempDir(), "metadata."+ext)
	tags := Tags{"TITLE": {"Track B"}, "ARTIST": {"海"}, "ALBUM": {"風"},
		"LYRICS": {strings.Repeat("[00:12.34]abcde\n", 1<<16)}}
	patch := Patch{Tags: tags}
	var data []byte
	if ext == "mp3" {
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.NoCompression}
		if err := enc.Encode(&buf, image.NewGray(image.Rect(0, 0, 1024, 1024))); err != nil {
			b.Fatal(err)
		}
		data = mp3Fixture(4 << 20)
		patch.ChangeCover, patch.Cover = true, buf.Bytes()
	} else {
		data = append(flacFixture(), bytes.Repeat(sound, (4<<20)/len(sound)-1)...)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		b.Fatal(err)
	}
	r, err := Read(path)
	if err != nil {
		b.Fatal(err)
	}
	r, _, err = Save(b.Context(), r, patch, false)
	if err != nil || !r.HasLyrics || ext == "mp3" && (!r.nativeMP3 || !r.HasCover) || ext == "flac" && !r.flac {
		b.Fatal(ext, "fixture", err)
	}
	return r
}

func BenchmarkMetadataSave(b *testing.B) {
	for _, ext := range []string{"mp3", "flac"} {
		b.Run(ext, func(b *testing.B) {
			r := metadataSample(b, ext)
			patches := [...]Patch{{Tags: Tags{"TITLE": {"Track A"}}}, {Tags: Tags{"TITLE": {"Track B"}}}}
			b.SetBytes(r.Size)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				var err error
				r, _, err = Save(b.Context(), r, patches[i], true)
				if err != nil {
					b.Fatal(err)
				}
				i ^= 1
			}
		})
	}
}

func BenchmarkMetadataRead(b *testing.B) {
	r := metadataSample(b, "mp3")
	b.Run("Probe", func(b *testing.B) {
		for b.Loop() {
			if s, err := Probe(r.Path); err != nil || s.Title != r.Title || !s.HasCover || !s.HasLyrics {
				b.Fatal(s, err)
			}
		}
	})
	b.Run("InspectFields", func(b *testing.B) {
		for b.Loop() {
			if s, tags, err := InspectFields(r.Path); err != nil || tags.First("TITLE") != r.Title || !s.HasCover || !s.HasLyrics {
				b.Fatal(s, err)
			}
		}
	})
	b.Run("Read", func(b *testing.B) {
		for b.Loop() {
			if got, err := Read(r.Path); err != nil || got.Revision != r.Revision {
				b.Fatal(got.Summary, err)
			}
		}
	})
}
