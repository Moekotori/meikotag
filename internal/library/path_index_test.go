//go:build linux || darwin

package library

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

func TestUnixPathIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "旧库 #1.sqlite")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	_, err = old.Exec(schema + draftSchema + `
        INSERT INTO tracks(id,path,size,modified,title,artist,album,format,ms,lyrics,cover)
        VALUES(42,'/A.wav',10,11,'upper','','','WAV',1000,0,0);
        INSERT INTO drafts(track_id,size,modified,revision,fields,has_art) VALUES(42,10,11,'v1','{}',0);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tracks := []media.Summary{{Path: "/a.wav", Title: "lower", Format: "WAV"}}
	if err = s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	if tracks[0].ID == 42 {
		t.Fatal("overwrote uppercase track")
	}
	var total, id int
	if err = s.db.QueryRow("SELECT totals.n,tracks.id FROM totals,tracks JOIN drafts ON drafts.track_id=tracks.id WHERE path='/A.wav'").Scan(&total, &id); err != nil || total != 2 || id != 42 {
		t.Fatal(err, total, id)
	}
	r, err := s.Query(t.Context(), Query{Text: "upper"})
	if err != nil || r.IDs.Len() != 1 || r.IDs.At(0) != 42 {
		t.Fatal(err, r.IDs.All())
	}
}

func TestUnixLyricCase(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	req := renameTrack(t, s, dir, "Song.wav", "new.wav")
	putRenameFile(t, filepath.Join(dir, "song.lrc"), "different song")
	putRenameFile(t, filepath.Join(dir, "Song.WAV.tlrc"), "same song")
	p, err := s.PlanRename(t.Context(), req.Track, req.To)
	if err != nil || len(p.Lyrics) != 1 || filepath.Base(p.Lyrics[0].From) != "Song.WAV.tlrc" {
		t.Fatal(p, err)
	}
}

func TestDesktopMetadata(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".Trashes/old.wav", ".Trash-1000/files/song.wav", ".Spotlight-V100/test.wav", ".fseventsd/a.wav", ".AppleDouble/b.wav", "._Song.wav", ".Trash-metal/live.wav", ".mix.wav"} {
		putRenameFile(t, filepath.Join(dir, name), "test")
	}
	ch := make(chan candidate, 16)
	var folders media.RhythmFolders
	if err := enumerate(t.Context(), dir, nil, ch, &folders); err != nil {
		t.Fatal(err)
	}
	if len(ch) != 2 {
		t.Fatalf("discovered %d files", len(ch))
	}
	for range 2 {
		item := <-ch
		if base := filepath.Base(item.path); item.err != nil || base != ".mix.wav" && base != "live.wav" {
			t.Fatal(item)
		}
	}
	path := filepath.Join(dir, "._Song.wav")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := enumerate(t.Context(), path, nil, ch, &folders); err != nil || len(ch) != 1 || (<-ch).path != path {
		t.Fatal("explicit file ignored", err)
	}
}

func TestDesktopPathScope(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	folder := filepath.Join(dir, "Mix_A%!#")
	other := filepath.Join(dir, "mix_A%!#")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	rows := []media.Summary{{Path: filepath.Join(folder, "lost.wav")}, {Path: filepath.Join(other, "second.wav")}, {Path: filepath.Join(folder+"1", "third.wav")}}
	if err := s.Put(rows); err != nil {
		t.Fatal(err)
	}
	if n, err := s.reconcile(t.Context(), []string{folder}, seenFiles{}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := s.hideRhythmPath(t.Context(), folder); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"unavailable", "rhythm_hidden"} {
		var count int
		var id int64
		if err := s.db.QueryRow("SELECT COUNT(*),min(track_id) FROM "+table).Scan(&count, &id); err != nil || count != 1 || id != rows[0].ID {
			t.Fatal(table, id, count, err)
		}
	}
}

func TestDesktopPathAlias(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	real := filepath.Join(dir, "音乐")
	link := filepath.Join(dir, "Music")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(real, "春.wav")
	if err := os.WriteFile(path, aliasWaveFixture(), 0600); err != nil {
		t.Fatal(err)
	}
	p, first, err := s.OpenForEdit(t.Context(), []string{path}, nil)
	if err != nil || first == nil || p.FirstID == 0 {
		t.Fatal(p, err)
	}
	if first.FileKey == "" {
		t.Skip("volume has no file identity")
	}
	alias := filepath.Join(link, "春.wav")
	again, r, err := s.OpenForEdit(t.Context(), []string{alias}, nil)
	if err != nil || r == nil || r.Path != path || again.FirstID != p.FirstID || again.Moved != 0 {
		t.Fatal(again, err)
	}
	if _, err = s.Scan(t.Context(), []string{alias}, nil); err != nil {
		t.Fatal(err)
	}
	if count, _, err := s.Statistics(t.Context()); err != nil || count.All != 1 {
		t.Fatal(count, err)
	}
}
