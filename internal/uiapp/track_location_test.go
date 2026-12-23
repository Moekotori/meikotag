package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/media"
)

func TestTitleLocation(t *testing.T) {
	path := tempWave(t)
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"暮色"}, "ARTIST": {"夏野"}, "ALBUM": {"夜行"}}}, false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(path), "另一个副本.wav")
	if err := os.WriteFile(other, b, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path, other)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	for _, size := range [][2]float32{{1600, 900}, {990, 640}} {
		tt.Resize(size[0], size[1])
		tt.Advance(time.Second)
		if !tt.HasExactText(filepath.Base(path)) || !tt.HasExactText(filepath.Base(other)) {
			t.Fatal("duplicate path labels missing", tt.Texts())
		}
	}
	_, peers, err := a.db.DisplayPage(t.Context(), []int64{a.active.Peek()})
	if err != nil || peers[a.active.Peek()] == "" {
		t.Fatal("duplicate outside page", peers, err)
	}
	for _, tc := range []struct{ path, peer, want string }{
		{"A/song.flac", "B/song.flac", "A/song.flac"},
		{"A/CD/song.flac", "B/CD/song.flac", "A/…/song.flac"},
		{"A/song.flac", "", ""},
	} {
		got := trackLocation(media.Summary{Path: filepath.FromSlash(tc.path), Title: "暮色"}, filepath.FromSlash(tc.peer))
		if got != filepath.FromSlash(tc.want) {
			t.Fatal(got, tc.want)
		}
	}
}
