package media

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise both frame counting and the Matroska tail layout on files of
// the same order as a small song. The cluster is opaque to metadata edits.
func BenchmarkFormatSave(b *testing.B) {
	frame := make([]byte, 512)
	copy(frame, []byte{0xff, 0xf1, 0x4c, 0x80, 64, 0x1f, 0xfc})
	adts := bytes.Repeat(frame, 8192)
	header := ebEncode(0x1a45dfa3, ebEncode(0x4282, []byte("matroska")))
	var track []byte
	for _, field := range [][]byte{
		ebEncode(0x83, []byte{2}), ebEncode(0xd7, []byte{1}), ebEncode(0x73c5, []byte{1}),
		ebEncode(0x86, []byte("A_AAC")), ebEncode(0xe1, ebEncode(0xb5, []byte{0x47, 0x3b, 0x80, 0})),
	} {
		track = append(track, field...)
	}
	seg := append(ebEncode(mkInfo, nil), ebEncode(mkTracks, ebEncode(0xae, track))...)
	seg = append(seg, ebEncode(mkCluster, adts)...)
	mka := append(header, ebEncode(mkSegment, seg)...)
	for _, sample := range []struct {
		ext  string
		data []byte
	}{{"adts", adts}, {"mka", mka}} {
		for _, mode := range []string{"Backup", "NoBackup"} {
			b.Run(sample.ext+"/"+mode, func(b *testing.B) {
				path := filepath.Join(b.TempDir(), "sample."+sample.ext)
				if err := os.WriteFile(path, sample.data, 0600); err != nil {
					b.Fatal(err)
				}
				r, err := Read(path)
				if err != nil {
					b.Fatal(err)
				}
				patches := [...]Patch{
					{Tags: Tags{"LYRICS": {strings.Repeat("[00:01.000]静\n", 50)}}},
					{Tags: Tags{"LYRICS": {strings.Repeat("[00:01.000]静\n", 200)}}},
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
}
