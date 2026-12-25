package echo

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

func TestRhythmEcho(t *testing.T) {
	src, db, file := analysisFixture(t, false)
	if _, err := db.Exec("ALTER TABLE tracks ADD COLUMN scan_game TEXT; UPDATE tracks SET scan_game='osu'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO tracks(id,path) VALUES(8,?)", filepath.Join(filepath.Dir(file), "Quaver", "Songs", "song.mp3")); err != nil {
		t.Fatal(err)
	}
	a, err := newAnalyzer(src, Scope{}, AnalysisOptions{BPM: true, Loudness: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := t.Context()
	var marked []string
	if err := a.GamePaths(ctx, func(paths []string) error {
		marked = append(marked, paths...)
		return nil
	}); err != nil || len(marked) != 1 || marked[0] != file {
		t.Fatal(marked, err)
	}
	stats, err := a.Stream(ctx, Scope{}, func(Item) error { return errors.New("imported game audio") })
	if err != nil || stats.Game != 2 || stats.Local != 0 {
		t.Fatal(stats, err)
	}
	ref := Ref{Source: src.Path, ID: "7", RawPath: file}
	if err := a.CheckCompletion(ctx, ref); !errors.Is(err, media.ErrRhythmGame) {
		t.Fatal(err)
	}
	item, err := a.lookup(ctx, a.db, ref.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []bool{false, true} {
		if marker {
			if _, err := db.Exec("UPDATE tracks SET scan_game=NULL"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(file), "song.tja"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if bpm, loud, uncertain, err := a.one(ctx, item); err != nil || bpm || loud || uncertain {
			t.Fatal(bpm, loud, uncertain, err)
		}
	}
}
