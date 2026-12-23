package uiapp

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

func TestEchoStandaloneSaves(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	paths := []string{tempWave(t), tempWave(t), tempWave(t)}
	a, tt := newTestView(t, paths...)
	defer a.shutdown()
	a.EnableEchoNotifications()
	defer a.CloseEchoNotifications()
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == len(paths) && !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil
	})
	journal := filepath.Join(root, "MeikoTag", "echo-saves-v1.sqlite")
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatal("unexpected save on open", err)
	}
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"独立保存"}}})
	a.save()
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.dirty.PeekLen() == 0 })
	if _, err := os.Stat(journal); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", journal+"?mode=ro&_query_only=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(n, rev int) {
		t.Helper()
		var count, last int
		if err := db.QueryRow("SELECT count(*),max(revision) FROM saved").Scan(&count, &last); err != nil || count != n || last != rev {
			t.Fatalf("save notifications %d/%d: %v", count, last, err)
		}
	}
	check(1, 1)
	a.runJob(job{batchPanel: batchPanel{targets: sliceSet(a.ids.Peek().All())}, values: media.Tags{"ALBUM": {"独立批量保存"}, "LYRICS": {"[00:00.00]新歌词"}}, backup: true, parallel: 3})
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.report.Peek() != nil })
	if a.report.Peek().Written != len(paths) {
		t.Fatal(a.report.Peek())
	}
	check(len(paths), len(paths)+1)
	for _, path := range paths {
		var got string
		if err := db.QueryRow("SELECT path FROM saved WHERE path=?", path).Scan(&got); err != nil || got != path {
			t.Fatal(got, err)
		}
	}
}
