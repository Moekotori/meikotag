package echo

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestSteamRejectsCommunity(t *testing.T) {
	src := Source{Path: filepath.Join(t.TempDir(), "library.sqlite")}
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"CREATE TABLE tracks(id TEXT PRIMARY KEY, path TEXT, title TEXT, artist TEXT, album TEXT, duration REAL, size_bytes INTEGER, mtime_ms INTEGER)",
		"PRAGMA application_id=0x4543484f",
	} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if IsSteamLibrary(src.Path) {
			t.Fatal("Community was discovered")
		}
		if _, err = Open(src); !errors.Is(err, ErrUnsupportedLibrary) {
			t.Fatal("read", err)
		}
		if _, err = newAnalyzer(src, Scope{}, AnalysisOptions{BPM: true}); !errors.Is(err, ErrUnsupportedLibrary) {
			t.Fatal("write", err)
		}
	}
}
