package uiapp

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
)

func TestEchoAnalysisSelection(t *testing.T) {
	decoder, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	src := echo.Source{Name: "测试曲库", Path: filepath.Join(dir, "library.sqlite")}
	t.Setenv("ECHO_GPUI_FFMPEG", decoder)
	t.Setenv("ECHO_GPUI_DB", src.Path)
	file := filepath.Join(dir, "tone.wav")
	if err = exec.Command(decoder, "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=1000:duration=2", file).Run(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,bpm REAL,library_hidden INTEGER DEFAULT 0,
 file_size INTEGER,modified_ms INTEGER,cue_hidden INTEGER DEFAULT 0,cue_file TEXT,cue_start REAL,cue_end REAL,tagged_integrated_lufs REAL);
 CREATE TABLE remote_tracks(track_id INTEGER PRIMARY KEY);
 CREATE TABLE local_track_loudness(track_id INTEGER PRIMARY KEY,integrated_lufs REAL NOT NULL,peak REAL);
 CREATE TABLE local_track_loudness_cache(track_id INTEGER PRIMARY KEY,file_bytes INTEGER,modified_seconds INTEGER,modified_nanos INTEGER,histogram TEXT);`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms,bpm,duration,title) VALUES(1,?,?,?,135,2,'tone')", file, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	store, err := library.Open(filepath.Join(dir, "meiko.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, _, err = store.OpenForEdit(t.Context(), []string{file}, nil); err != nil {
		t.Fatal(err)
	}
	app := New(store, nil)
	tt := ui.NewTester(app.View, 1600, 900)
	tt.SetScale(1.6)
	defer tt.Close()
	eventually(t, tt, func() bool { return app.current.Peek() != nil })
	app.c.Post(app.analyzeSelected)
	eventually(t, tt, func() bool { return tt.HasText("已选 1 首 · 按完整路径匹配") })
	tt.Advance(time.Second)
	if err := tt.Click("分析并回传…"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return tt.HasText("开始分析") })
	if q := app.prompt.Peek(); q == nil || !strings.Contains(q.detail, src.Path) {
		t.Fatal("unexpected destination")
	}
	var n int
	if err = db.QueryRow("SELECT count(*) FROM local_track_loudness").Scan(&n); err != nil || n != 0 {
		t.Fatal("write before confirmation", err, n)
	}
	tt.Advance(time.Second)
	if err := tt.Click("开始分析"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool {
		return !app.scanning.Peek() && len(app.current.Peek().echo) > 0 && app.current.Peek().echo[0].Loudness != ""
	})
	var bpm, lufs float64
	if err = db.QueryRow("SELECT bpm,integrated_lufs FROM tracks JOIN local_track_loudness ON track_id=id").Scan(&bpm, &lufs); err != nil || bpm != 135 || lufs > -20 || lufs < -22 {
		t.Fatal(err, bpm, lufs)
	}

	// After ECHO reindexes a file only explicit relinking can replace the ID.
	if _, err = db.Exec("UPDATE tracks SET id=2"); err != nil {
		t.Fatal(err)
	}
	editor := app.current.Peek()
	app.c.Post(func() {
		app.set(editor, "TITLE", []string{"未保存标题"})
		app.analyzeSelected()
	})
	eventually(t, tt, func() bool { return tt.HasText("已选 1 首 · 按完整路径匹配") })
	tt.Advance(time.Second)
	if err = tt.Click("关联所选"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return !app.scanning.Peek() && len(editor.echo) == 1 && editor.echo[0].Ref.ID == "2" })
	if app.current.Peek() != editor || editor.track().Title != "未保存标题" {
		t.Fatal("draft replaced")
	}
	if err = db.QueryRow("SELECT count(*) FROM local_track_loudness WHERE track_id=2").Scan(&n); err != nil || n != 0 {
		t.Fatal("link wrote analysis", err, n)
	}
}
