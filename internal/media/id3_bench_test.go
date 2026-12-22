package media

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func mp3Fixture(size int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	return bytes.Repeat(frame, size/len(frame))
}

// The normalizer must not add a second pass over the MPEG payload.
func BenchmarkRecordingSave(b *testing.B) {
	for _, mode := range []string{"Backup", "NoBackup"} {
		b.Run(mode, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "sample.mp3")
			if err := os.WriteFile(path, mp3Fixture(4<<20), 0600); err != nil {
				b.Fatal(err)
			}
			r, err := Read(path)
			if err != nil || !r.nativeMP3 {
				b.Fatal("native MP3", err)
			}
			patches := [...]Patch{
				{Tags: Tags{"MUSICBRAINZ_TRACKID": {"11111111-1111-4111-8111-111111111111"}, "MUSICBRAINZ_ALBUMID": {"22222222-2222-4222-8222-222222222222"}}},
				{Tags: Tags{"MUSICBRAINZ_TRACKID": {"33333333-3333-4333-8333-333333333333"}, "MUSICBRAINZ_ALBUMID": {"44444444-4444-4444-8444-444444444444"}}},
			}
			b.SetBytes(r.Size)
			b.ReportAllocs()
			n := 0
			for b.Loop() {
				r, _, err = Save(b.Context(), r, patches[n], mode == "Backup")
				if err != nil {
					b.Fatal(err)
				}
				n ^= 1
			}
		})
	}
}
