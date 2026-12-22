package library

import (
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

// The same tiny track is moved back and forth. Include preview, verification,
// the actual rename and the SQLite commit, independent of the audio codec.
func BenchmarkRename(b *testing.B) {
	for _, mode := range []string{"Audio", "WithLyricsAndPlaylist"} {
		b.Run(mode, func(b *testing.B) {
			root := b.TempDir()
			s, err := Open(filepath.Join(root, "catalog.sqlite"))
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			dir := filepath.Join(root, "album")
			if err := os.Mkdir(dir, 0700); err != nil {
				b.Fatal(err)
			}
			a, z := filepath.Join(dir, "a.wav"), filepath.Join(dir, "z.wav")
			files := map[string]string{a: "audio"}
			if mode != "Audio" {
				files[filepath.Join(dir, "a.lrc")] = "[00:01]夜航"
				files[filepath.Join(root, "album.m3u8")] = "album/a.wav\r\n"
			}
			for path, raw := range files {
				if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
					b.Fatal(err)
				}
			}
			stamp, err := media.FileStamp(a)
			if err != nil {
				b.Fatal(err)
			}
			ts := []media.Summary{{Path: a, Stamp: stamp, Format: "WAV"}}
			if err = s.Put(ts); err != nil {
				b.Fatal(err)
			}
			track := ts[0]
			b.ReportAllocs()
			for b.Loop() {
				p, err := s.PlanRename(b.Context(), track, z)
				if err != nil {
					b.Fatal(err)
				}
				if err = s.Rename(b.Context(), p); err != nil {
					b.Fatal(err)
				}
				track.Path, z = z, track.Path
			}
		})
	}
}
