package media

import (
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkProbeFLAC(b *testing.B) {
	path := filepath.Join(b.TempDir(), "probe.flac")
	if err := os.WriteFile(path, flacFixture(), 0600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if s, err := Probe(path); err != nil || s.Rate != 44100 {
			b.Fatal(s, err)
		}
	}
}
