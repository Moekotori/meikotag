package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

func TestEchoLinkSelection(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "title.mp3")
	other := filepath.Join(root, "album", "title.mp3")
	if err := os.WriteFile(file, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "library.sqlite")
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
	exec("PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT UNIQUE,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER)")
	exec("INSERT INTO tracks(id,path,file_size,modified_ms) VALUES(7,?,?,?)", file, info.Size(), info.ModTime().Round(time.Millisecond).UnixMilli()-1)
	s := newStore(t)
	if err = s.Put([]media.Summary{{Path: file, Title: "我的标题"}, {Path: other, Title: "同名文件"}}); err != nil {
		t.Fatal(err)
	}
	var id, alt int64
	for key, dest := range map[string]*int64{file: &id, other: &alt} {
		if err = s.db.QueryRow("SELECT id FROM tracks WHERE path=?", key).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	check := func(relink bool, want string) {
		t.Helper()
		var refs []echo.Ref
		for ref, err := range s.LinkEchoSelection(t.Context(), path, []int64{id, alt}, relink) {
			if err != nil {
				t.Fatal(err)
			}
			refs = append(refs, ref)
		}
		if len(refs) != 2 || refs[0].ID != want || refs[1].ID != "" {
			t.Fatal(refs)
		}
		stored, err := s.EchoRefs(t.Context(), id)
		if err != nil || want == "" && len(stored) != 0 || want != "" && (len(stored) != 1 || stored[0] != refs[0]) {
			t.Fatal(stored, err)
		}
	}
	check(false, "")
	exec("UPDATE tracks SET modified_ms=modified_ms+1")
	check(false, "7")
	exec("UPDATE tracks SET id=8")
	check(false, "7")
	check(true, "8")
	if local, err := s.Track(id); err != nil || local.Title != "我的标题" {
		t.Fatal(local, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, err := range s.LinkEchoSelection(ctx, path, []int64{id}, true) {
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}
