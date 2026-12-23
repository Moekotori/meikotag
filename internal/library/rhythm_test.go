package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestRhythmLegacyVisibility(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "test.sqlite")
	game := filepath.Join(root, "pack_100%!")
	if err := os.Mkdir(game, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(game, "chart.osu"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tracks := []media.Summary{
		{Path: filepath.Join(root, "regular.mp3"), Title: "visible"},
		{Path: filepath.Join(game, "audio.mp3"), Title: "hidden", Stamp: media.Stamp{Modified: -1}},
		{Path: filepath.Join(root, "BMS", "sample.wav"), Title: "hidden"},
	}
	if err := db.Put(tracks); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`DELETE FROM prefs WHERE k='rhythmVisibility';
		INSERT INTO unavailable VALUES(2);
		INSERT INTO prefs VALUES('echoBatch','first');
		INSERT INTO echo_links VALUES(1,'source','1','a','first'),(2,'source','2','b','first')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []Query{{}, {Filter: "echo"}, {Filter: "tags"}, {Filter: "dirty"}, {Sort: "duration"}, {Text: "hidden"}, {Filter: "lost"}} {
			want := []int64{1}
			if q.Text != "" || q.Filter == "lost" {
				want = nil
			}
			got, err := db.QueryWithDrafts(t.Context(), q, []int64{1, 2, 3})
			if err != nil || !slices.Equal(want, got.IDs.All()) || got.HasSnapshots || got.Counts != (Counts{1, 1, 1, 1, 0}) {
				t.Fatalf("query %+v: %+v, %v", q, got, err)
			}
		}
		if tr, err := db.Track(2); err != nil || tr.Path != tracks[1].Path {
			t.Fatal("lost hidden record", tr, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
