package playlist

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	textcodec "meikotag/internal/charset"
)

func TestCueAndLegacyPaths(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ enc, mark, old, next string }{
		{"Shift JIS", "", "君の名は", "夏の風"},
		{"Big5", "", "繁體音樂", "風雨"},
		{"EUC-KR", "", "안녕하세요", "사랑해요"},
		{"Windows-1251", "", "Привет мир", "Мир"},
		{"UTF-32 LE", "\xff\xfe\x00\x00", "音楽", "音楽🌊"},
		{"UTF-32 BE", "", "音楽", "音楽🌊"},
	} {
		t.Run(tc.enc, func(t *testing.T) {
			before := "REM FILE \"" + tc.old + ".wav\"\r\nTITLE \"" + tc.old + "\"\r\n  FILE \"" + tc.old + ".wav\" WAVE\r\n TRACK 01 AUDIO\r\n    INDEX 01 00:00:00\r\nFILE other.wav WAVE\r\n"
			after := strings.Replace(before, "  FILE \""+tc.old+".wav\"", "  FILE \""+tc.next+".wav\"", 1)
			enc := func(s string) []byte {
				raw, e := textcodec.Codec(tc.enc).NewEncoder().String(s)
				if e != nil {
					t.Fatal(e)
				}
				return []byte(tc.mark + raw)
			}
			got, hits, err := Rewrite(t.Context(), filepath.Join(root, "CD.CUE"), enc(before), func(path string) (string, int64) {
				if path == filepath.Join(root, tc.old+".wav") {
					return tc.next + ".wav", 4
				}
				return "", 0
			})
			if err != nil || hits[4] != 1 || !bytes.Equal(got, enc(after)) {
				t.Fatal(err, hits, string(got))
			}
		})
	}
	lookup := func(path string) (string, int64) { return "new name.wav", 3 }
	got, _, e := Rewrite(t.Context(), filepath.Join(root, "record.cue"), []byte("FILE old.wav WAVE"), lookup)
	if e != nil || string(got) != "FILE \"new name.wav\" WAVE" {
		t.Fatal(e, string(got))
	}
	if _, _, e := Rewrite(t.Context(), filepath.Join(root, "bad.cue"), []byte("FILE \"old.wav WAVE\n"), lookup); e == nil {
		t.Fatal("broken quotes")
	}
}

func TestCueLiteralAndMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "album.cue")
	lookup := func(p string) (string, int64) {
		if filepath.Base(p) == "old song.mp3" {
			return "upgraded.flac", 1
		}
		return "", 0
	}
	in := []byte("FILE old%20song.mp3 MP3\r\n")
	if got, counts, e := Rewrite(t.Context(), path, in, lookup); e != nil || len(counts) != 0 || !bytes.Equal(got, in) {
		t.Fatal(string(got), counts, e)
	}
	if _, _, e := Rewrite(t.Context(), path, []byte("FILE \"old song.mp3\" MP3\r\n"), lookup); e == nil {
		t.Fatal("changed cue container")
	}
}

func TestPlaylistDeclaredCharset(t *testing.T) {
	root := t.TempDir()
	lookup := func(path string) (string, int64) {
		if path == filepath.Join(root, "old.wav") {
			return "Ελλάδα.wav", 3
		}
		return "", 0
	}
	for _, tc := range []struct{ file, source string }{
		{"test.m3u", "#EXTM3U\n#EXTENC:Windows-1253\nold.wav\n"},
		{"test.wpl", "<?xml version='1.0' encoding='CP1253'?>\n<smil><media src='old.wav'/></smil>"},
	} {
		expect, _ := textcodec.Codec("CP1253").NewEncoder().String(strings.Replace(tc.source, "old.wav", "Ελλάδα.wav", 1))
		got, count, e := Rewrite(t.Context(), filepath.Join(root, tc.file), []byte(tc.source), lookup)
		if e != nil || string(got) != expect || count[3] != 1 {
			t.Fatal(e, count, string(got))
		}
	}
	if _, _, e := Rewrite(t.Context(), filepath.Join(root, "test.m3u"), []byte("#EXTENC:Windows-1252\nold.wav\n"), lookup); e == nil {
		t.Fatal("unrepresentable edit accepted")
	}
	if _, _, e := Rewrite(t.Context(), filepath.Join(root, "test.m3u"), []byte("#EXTENC:US-ASCII\nold.wav\n"), lookup); e == nil {
		t.Fatal("broke explicit ASCII declaration")
	}
}
