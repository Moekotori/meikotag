package media

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkSave measures the verified file replacement, excluding fixture
// creation, the initial read and the separate SQLite update.
func BenchmarkSave(b *testing.B) {
	for _, tc := range []struct {
		name   string
		backup bool
	}{{"Backup", true}, {"NoBackup", false}} {
		b.Run(tc.name, func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "sample.flac")
			// flacFixture already contains one block of synthetic audio.
			data := append(flacFixture(), bytes.Repeat(sound, (4<<20)/len(sound)-1)...)
			if err := os.WriteFile(path, data, 0600); err != nil {
				b.Fatal(err)
			}
			r, err := Read(path)
			if err != nil {
				b.Fatal(err)
			}
			patches := [...]Patch{
				{Tags: Tags{"TITLE": {"Track A"}}},
				{Tags: Tags{"TITLE": {"Track B"}}},
			}
			b.SetBytes(r.Size)
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				r, _, err = Save(b.Context(), r, patches[i], tc.backup)
				if err != nil {
					b.Fatal(err)
				}
				i ^= 1
			}
		})
	}
}
