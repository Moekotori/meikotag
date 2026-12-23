package media

import (
	"os"
	"path/filepath"
	"testing"
)

// Use the same validated AU and edit on the previous companion-only
// implementation and the embedded writer, excluding the first save.
func BenchmarkAUSave(b *testing.B) {
	for _, tc := range []struct {
		name   string
		backup bool
	}{{"Backup", true}, {"NoBackup", false}} {
		b.Run(tc.name, func(b *testing.B) {
			const payload = 4 << 20
			path := filepath.Join(b.TempDir(), "recording.au")
			data := make([]byte, 4, payload+24)
			copy(data, ".snd")
			for _, v := range []uint32{24, payload, 3, 44100, 2} {
				data = be.AppendUint32(data, v)
			}
			if e := os.WriteFile(path, data[:cap(data)], 0600); e != nil {
				b.Fatal(e)
			}
			r, e := Read(path)
			if e != nil {
				b.Fatal(e)
			}
			edits := []Patch{{Tags: Tags{"TITLE": {"Track A"}}}, {Tags: Tags{"TITLE": {"Track B"}}}}
			r, _, e = Save(b.Context(), r, edits[1], tc.backup)
			if e != nil {
				b.Fatal(e)
			}
			b.ReportAllocs()
			k := 0
			for b.Loop() {
				r, _, e = Save(b.Context(), r, edits[k], tc.backup)
				if e != nil {
					b.Fatal(e)
				}
				k ^= 1
			}
		})
	}
}
