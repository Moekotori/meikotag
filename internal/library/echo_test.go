package library

import (
	"database/sql"
	"path/filepath"
	"testing"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

func TestEchoSnapshotAndGuards(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "library.sqlite")
	file := filepath.Join(root, "Music-2", "title.dsf")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER,missing INTEGER,cue_file TEXT,bpm REAL);
        CREATE TABLE liked_tracks(track_id INTEGER);
        CREATE TABLE catalog_folders(path TEXT,watch_enabled INTEGER);
        CREATE TABLE track_tag_writes(path BLOB);
        CREATE TABLE original_imported_lyrics(track_id INTEGER PRIMARY KEY, lines_json TEXT,plain_lyrics TEXT,offset_ms INTEGER,override_json TEXT);
        INSERT INTO liked_tracks VALUES (7);
        INSERT INTO original_imported_lyrics VALUES(7,'','[00:02.00]风',0,'');`)
	exec("INSERT INTO catalog_folders VALUES(?,1)", filepath.Join(root, "Music"))
	for i, p := range []string{file, "echo-remote://x", file + "#cueTrack=1", filepath.Join(root, "missing.dff")} {
		exec("INSERT INTO tracks VALUES(?,?, '冬', 'A', 'B', 199.125, 1000, 1298987, ?, '', 110.0)", 7+i, p, i == 3)
	}
	if wrong, e := Open(path); e == nil {
		wrong.Close()
		t.Fatal("allowed writing into ECHO database")
	}
	ctx := t.Context()
	store := newStore(t)
	src := echo.Source{Path: path}
	stats, e := store.ImportEcho(ctx, src, echo.Scope{Kind: "all"}, nil)
	if e != nil || stats.Local != 1 || stats.Remote != 1 || stats.Cue != 1 || stats.Hidden != 1 {
		t.Fatal(stats, e)
	}
	got, e := store.Query(ctx, Query{Text: "冬"})
	if e != nil || got.IDs.Len() != 1 {
		t.Fatal(got, e)
	}
	id := got.IDs.At(0)
	r, e := store.Track(id)
	if e != nil || r.Modified >= 0 || r.Path != file || r.Millis != 199125 || !r.HasLyrics {
		t.Fatal(r, e)
	}
	if e = store.CheckEcho(ctx, id, file); e != nil {
		t.Fatal(e)
	}
	ds := store.EchoDetails(ctx, id)
	if len(ds) != 1 || ds[0].Warning != "" || !ds[0].Liked || ds[0].Watch || ds[0].Tags.First("BPM") != "110" || ds[0].Lyrics.First("LYRICS") != "[00:02.00]风" {
		t.Fatalf("%+v", ds)
	}
	exec("INSERT INTO catalog_folders VALUES(?,1)", filepath.Dir(file))
	ds = store.EchoDetails(ctx, id)
	if len(ds) != 1 || !ds[0].Watch {
		t.Fatalf("folder: %+v", ds)
	}
	exec("ALTER TABLE tracks ADD COLUMN library_hidden INTEGER DEFAULT 0;CREATE TABLE remote_tracks(track_id INTEGER PRIMARY KEY)")
	exec("UPDATE tracks SET artist='Updated',album='Revised' WHERE id=7;DELETE FROM original_imported_lyrics")
	if _, e = store.ImportEcho(ctx, src, echo.Scope{}, nil); e != nil {
		t.Fatal(e)
	}
	if snapshot, err := store.Track(id); err != nil || snapshot.Artist != "Updated" || snapshot.Album != "Revised" || snapshot.HasLyrics {
		t.Fatal(snapshot, err)
	}
	session, closeSession := EchoSession(ctx)
	defer closeSession()
	for _, q := range []string{"UPDATE tracks SET library_hidden=1", "UPDATE tracks SET missing=1", "UPDATE tracks SET cue_file='x.cue'", "INSERT INTO remote_tracks VALUES(7)"} {
		if err := store.CheckEcho(session, id, file); err != nil {
			t.Fatal(err)
		}
		exec(q)
		if err := store.CheckEcho(session, id, file); err == nil {
			t.Fatal("stale link accepted", q)
		}
		exec("UPDATE tracks SET library_hidden=0,missing=0,cue_file='' WHERE id=7;DELETE FROM remote_tracks")
	}
	r.Title = "local"
	r.Modified = 1234
	if e = store.Put([]media.Summary{r}); e != nil {
		t.Fatal(e)
	}
	if _, e = store.ImportEcho(ctx, src, echo.Scope{Kind: "liked"}, nil); e != nil {
		t.Fatal(e)
	}
	if s, e := store.Track(id); e != nil || s.Title != "local" {
		t.Fatal(s, e)
	}
	exec("INSERT INTO track_tag_writes VALUES(?)", []byte(file))
	if e = store.CheckEcho(ctx, id, file); e == nil {
		t.Fatal("pending ECHO write ignored")
	}
	exec("DELETE FROM track_tag_writes")
	exec("UPDATE tracks SET path='elsewhere' WHERE id=7")
	if e = store.CheckEcho(ctx, id, file); e == nil {
		t.Fatal("moved file accepted")
	}
	var title string
	if err = db.QueryRow("SELECT title FROM tracks WHERE id=7").Scan(&title); err != nil || title != "冬" {
		t.Fatal("source mutated", title, err)
	}
}

func TestEchoAliasSurvivesFileChecks(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	ref := []echo.Ref{{Source: "catalog", ID: "101", RawPath: "audio.mp3"}}
	snapshot := []media.Summary{{Path: "audio.mp3", Title: "夏の歌", LibraryTitle: "夏の歌", Stamp: media.Stamp{Modified: -1}}}
	if err := s.put(snapshot, nil, ref, "first"); err != nil {
		t.Fatal(err)
	}
	id := snapshot[0].ID
	file := media.Summary{ID: id, Path: "audio.mp3", Artist: "Artist", Album: "Album", Stamp: media.Stamp{Modified: 10}}
	if err := s.UpdateProbe(ctx, snapshot[0], file); err != nil {
		t.Fatal(err)
	}
	check := func(name string) {
		t.Helper()
		got, err := s.Track(id)
		if err != nil || got.DisplayTitle() != name || got.Title != "" || got.Artist != "Artist" {
			t.Fatal(got, err)
		}
		hits, err := s.Query(ctx, Query{Text: name, Filter: "tags", Sort: "title"})
		if err != nil || hits.IDs.Len() != 1 || hits.IDs.At(0) != id {
			t.Fatal(hits, err)
		}
	}
	check("夏の歌")
	file.Modified++
	if err := s.Put([]media.Summary{file}); err != nil {
		t.Fatal(err)
	}
	check("夏の歌")
	snapshot[0].Title, snapshot[0].LibraryTitle = "冬之歌", "冬之歌"
	if err := s.put(snapshot, nil, ref, "second"); err != nil {
		t.Fatal(err)
	}
	check("冬之歌")
	if hits, e := s.Query(ctx, Query{Text: "夏の歌"}); e != nil || hits.IDs.Len() != 0 {
		t.Fatal(hits, e)
	}
}

func TestTableMatchOnlySelection(t *testing.T) {
	targets := []Target{
		{media.Summary{ID: 1, Path: filepath.Join("A", "song.mp3")}, []echo.Ref{{ID: "10"}}},
		{media.Summary{ID: 2, Path: filepath.Join("B", "song.mp3")}, []echo.Ref{{ID: "20"}}},
	}
	row := echo.TableRow{ID: "20", Filename: "song.mp3"}
	if chosen, e := MatchTable([]echo.TableRow{row}, targets); e != nil || len(chosen) != 1 || chosen[0].Track.ID != 2 {
		t.Fatal(chosen, e)
	}
	for _, rows := range [][]echo.TableRow{
		{row, row}, {{Filename: "song.mp3"}}, {{ID: "99", Filename: "song.mp3"}}, {{ID: "20", Filename: "other.mp3"}},
	} {
		if _, e := MatchTable(rows, targets); e == nil {
			t.Fatal(rows)
		}
	}
}
