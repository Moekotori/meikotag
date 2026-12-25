package uiapp

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func isolatedEchoRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("XDG_DATA_HOME", root)
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", root)
		root = filepath.Join(root, "Library", "Application Support")
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestEchoStandaloneSaves(t *testing.T) {
	root := isolatedEchoRoot(t)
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
	openSuccessfulReport(t, a, tt)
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

func TestEchoGuardedRequest(t *testing.T) {
	for _, n := range []int{1, 2} {
		root := isolatedEchoRoot(t)
		source := filepath.Join(root, "library.sqlite")
		db, err := sql.Open("sqlite3", source)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		exec := func(sql string, args ...any) {
			if _, err := db.Exec(sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec("PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT UNIQUE,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER); CREATE TABLE track_tag_writes(path BLOB)")
		paths := []string{tempWave(t), tempWave(t)}[:n]
		for i, p := range paths {
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			exec("INSERT INTO tracks(id,path,file_size,modified_ms) VALUES(?,?,?,?)", i+5, p, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli())
		}
		store, err := library.Open(filepath.Join(root, "index.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		out, err := os.CreateTemp(root, "out")
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		app := New(store, paths)
		app.online = rhythmClient{}
		app.EnableEchoNotifications()
		defer app.CloseEchoNotifications()
		app.CompleteEchoRequest(nil, out, source)
		if fi, _ := out.Stat(); fi.Size() != 0 {
			t.Fatal("premature acknowledgement")
		}
		tt := ui.NewTester(app.View, 1490, 948)
		eventually(t, tt, func() bool { return app.popMatch.Peek() != nil || app.batch.Peek() != nil })
		data, err := os.ReadFile(out.Name())
		if err != nil || string(data) != fmt.Sprintf("ECHO-READY %d\n", n) {
			t.Fatal(string(data), err)
		}
		id := app.ids.Peek().At(0)
		track, err := store.Track(id)
		if err != nil {
			t.Fatal(err)
		}
		exec("INSERT INTO track_tag_writes VALUES(?)", []byte(track.Path))
		if err := store.CheckEcho(t.Context(), id, track.Path); err == nil || !strings.Contains(err.Error(), "待处理") {
			t.Fatal("missed queued write", err)
		}
		exec("DELETE FROM track_tag_writes")
		if err := store.CheckEcho(t.Context(), id, track.Path); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			app.popMatch.Set(nil)
			app.apply(app.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"New"}}})
			app.save()
			eventually(t, tt, func() bool { return !app.writing.Peek() && app.dirty.PeekLen() == 0 })
			j, err := sql.Open("sqlite3", filepath.Join(root, "MeikoTag", "echo-saves-v1.sqlite")+"?mode=ro")
			if err != nil {
				t.Fatal(err)
			}
			defer j.Close()
			var before, after int64
			if err = j.QueryRow("SELECT old_ns,new_ns FROM saved JOIN save_facts USING(revision) WHERE path=? AND bpm_changed=0", track.Path).Scan(&before, &after); err != nil {
				t.Fatal(err)
			}
			info, _ := os.Stat(track.Path)
			if before == 0 || after != info.ModTime().UnixNano() {
				t.Fatal(before, after, info.ModTime().UnixNano())
			}
		}
		tt.Close()
	}
}

func TestEchoFailedRequest(t *testing.T) {
	root := t.TempDir()
	store, err := library.Open(filepath.Join(root, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	out, err := os.CreateTemp(root, "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	a := New(store, []string{tempWave(t)})
	a.CompleteEchoRequest(nil, out, filepath.Join(root, "missing.sqlite"))
	tt := ui.NewTester(a.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool { return a.echoSaves.answered })
	data, _ := os.ReadFile(out.Name())
	if string(data) != "ECHO-FAILED\n" {
		t.Fatal(string(data))
	}
}
