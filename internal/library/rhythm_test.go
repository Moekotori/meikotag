package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	for attempt := range 2 {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var progress [][2]int
		if err := db.PrepareIndex(t.Context(), func(done, total int) {
			progress = append(progress, [2]int{done, total})
		}); err != nil {
			t.Fatal(err)
		}
		if attempt == 0 && !slices.Equal(progress, [][2]int{{0, 0}, {0, 3}, {3, 3}}) || attempt == 1 && len(progress) > 0 {
			t.Fatalf("unexpected index progress on open %d: %v", attempt, progress)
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

func TestResumeIndexCheck(t *testing.T) {
	root := t.TempDir()
	db, err := Open(filepath.Join(root, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tracks := make([]media.Summary, 516)
	for i := range tracks {
		tracks[i].Path = filepath.Join(root, strconv.Itoa(i)+".flac")
	}
	if err := db.Put(tracks); err != nil {
		t.Fatal(err)
	}
	if err := db.hideRhythmFiles(t.Context(), []string{tracks[0].Path, tracks[1].Path}); err != nil {
		t.Fatal(err)
	}
	db.legacyRhythm = true
	if err := db.SetPreference("rhythmVisibility", "0"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = db.PrepareIndex(ctx, func(done, total int) {
		if done == 514 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || db.Preference("rhythmVisibility") != "0" {
		t.Fatal("incomplete check marked as finished", err)
	}
	var steps []int
	err = db.PrepareIndex(t.Context(), func(done, total int) {
		if total != 0 {
			steps = append(steps, done)
		}
	})
	if err != nil || !slices.Equal(steps, []int{2, 514, 516}) || db.Preference("rhythmVisibility") != "1" {
		t.Fatal(steps, err)
	}
	result, err := db.Query(t.Context(), Query{})
	if err != nil || result.IDs.Len() != 514 || result.IDs.At(0) != 3 {
		t.Fatal(result.Counts, err)
	}
}
