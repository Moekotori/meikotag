package uiapp

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestWelcomeEchoDiscovery(t *testing.T) {
	root := isolatedEchoRoot(t)
	t.Setenv("ECHO_GPUI_DB", "")
	t.Setenv("ECHO_GPUI_PROFILE_ROOT", "")
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return tt.HasText("未找到本机曲库") })
	if !tt.HasText("选择曲库文件") {
		t.Fatal("missing manual fallback")
	}
	tt.SetWindowActive(false)
	tt.Frame()
	dir := filepath.Join(root, "ECHO GPUI")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "library.sqlite")
	other := filepath.Join(t.TempDir(), "library.sqlite")
	db, err := sql.Open("sqlite3", other)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER)")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	found, previous := discoverEchoSources(other)
	if previous != 0 || len(found) != 1 || found[0].Path != other {
		t.Fatalf("previous manual library not found: %v, %d", found, previous)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	tt.SetWindowActive(true)
	eventually(t, tt, func() bool { return tt.HasExactText("ECHO Steam") })
	if tt.HasText("未找到本机曲库") || a.openEcho.Peek() || a.scanning.Peek() {
		t.Fatal("discovery should only offer the library", tt.Texts())
	}
	clickControl(t, tt, "ECHO Steam")
	eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
	if a.echoStart.Path != path {
		t.Fatal(a.echoStart)
	}

}
