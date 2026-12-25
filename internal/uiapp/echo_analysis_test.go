package uiapp

import (
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
)

func TestEchoAnalysisSelection(t *testing.T) {
	isolatedEchoRoot(t)
	t.Setenv("ECHO_GPUI_PROFILE_ROOT", "")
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
	captureWorkbench(t, tt, "echo-sidebar")
	// The library picker can analyze a scope without importing it. Cancelling
	// must not leave a selection, link or write behind.
	app.c.Post(func() { app.openEchoFrom(src) })
	eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
	tt.Advance(time.Second)
	clickControl(t, tt, "分析并回传…")
	tt.Advance(time.Second)
	if req := app.echoAnalysis.Peek(); req == nil || req.src != src || req.scope.Kind != "all" || req.ids != nil {
		t.Fatal("library scope changed", req)
	}
	captureWorkbench(t, tt, "echo-analysis-parallel")
	if !tt.HasText("自动 · ") {
		t.Fatal("missing automatic concurrency")
	}
	clickControl(t, tt, "并发分析数量")
	tt.Advance(time.Second)
	clickControl(t, tt, "3 首")
	tt.Advance(time.Second)
	if picker, ok := tt.AccessNamed("并发分析数量"); !ok || picker.Value != "3 首" {
		t.Fatal("manual concurrency", picker)
	}
	clickControl(t, tt, "并发分析数量")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if picker, ok := tt.AccessNamed("并发分析数量"); !ok || picker.Value != "32 首" {
		t.Fatal("maximum concurrency", picker)
	}
	clickControl(t, tt, "响度分析")
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	if app.scanning.Peek() || app.echoAnalysis.Peek() != nil || len(app.current.Peek().echo) != 0 || app.choices.EchoAnalysisWorkers != 0 {
		t.Fatal("cancel started a job or changed the editor")
	}
	app.c.Post(app.analyzeSelected)
	eventually(t, tt, func() bool { return tt.HasText("已选 1 首 · 按完整路径匹配") })
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "echo-analysis-picker")
	if err := tt.Click("分析并回传…"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return tt.HasText("开始分析") })
	if req := app.echoAnalysis.Peek(); req == nil || req.src.Path != src.Path || len(req.ids) != 1 || !tt.HasText(src.Path) {
		t.Fatal("unexpected destination")
	}
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "echo-analysis")
	if _, ok := tt.AccessNamed("并发分析数量"); ok {
		t.Fatal("single track should not change the batch setting")
	}
	for _, name := range []string{"BPM 分析", "响度分析"} {
		if control, ok := tt.AccessNamed(name); !ok || !control.Checked {
			t.Fatal("expected checked option", name, control)
		}
		clickControl(t, tt, name)
	}
	if start, ok := tt.AccessNamed("开始分析"); !ok || !start.Disabled || !tt.HasText("请至少选择一项分析") {
		t.Fatal("empty analysis enabled", start)
	}
	clickControl(t, tt, "响度分析")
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
	if !tt.HasText("已写回响度 1 首") || tt.HasText("BPM 0 首") {
		t.Fatal("reported unrequested fields", tt.Texts())
	}

	// The detail action stays pinned to this track, even in a compact window.
	tt.SetScale(1)
	tt.Resize(990, 640)
	tt.Advance(11 * time.Second)
	clickControl(t, tt, "ECHO")
	tt.Advance(time.Second)
	clickControl(t, tt, "分析并回传…")
	tt.Advance(time.Second)
	if req := app.echoAnalysis.Peek(); req == nil || req.src.Path != src.Path || len(req.ids) != 1 || req.ids[0] != app.current.Peek().record.ID {
		t.Fatal("single track scope changed", req)
	}
	for _, name := range []string{"BPM 分析", "响度分析", "开始分析"} {
		if b, ok := tt.Find(name); !ok || b.X < 0 || b.Y < 0 || b.X+b.W > 990 || b.Y+b.H > 640 {
			t.Fatal("clipped analysis control", name, b)
		}
	}
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)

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

	// Track 3 is neither imported nor selected. A remembered scope and the
	// open editor must not narrow the whole-library shortcut.
	second := filepath.Join(dir, "other.wav")
	if out, err := exec.Command(decoder, "-v", "error", "-f", "lavfi", "-i", `aevalsrc=0.65*sin(2*PI*100*t)*exp(-35*mod(t\,0.5)):s=44100:d=12`, "-ac", "2", second).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	fi, err = os.Stat(second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms,duration,title) VALUES(3,?,?,?,12,'other')", second, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	parallel := app.parallel.Peek()
	app.c.Post(func() { app.choices.EchoPath, app.choices.EchoScope = src.Path, "liked/" })
	tt.Advance(time.Second)
	clickControl(t, tt, "全库分析")
	eventually(t, tt, func() bool {
		start, ok := tt.AccessNamed("开始分析")
		return ok && !start.Disabled && tt.HasText(src.Path)
	})
	if req := app.echoAnalysis.Peek(); req == nil || req.scope.Kind != "all" || req.ids != nil || app.openEcho.Peek() {
		t.Fatal("shortcut did not directly target the whole library", req)
	}
	tt.Advance(time.Second)
	for _, name := range []string{"浏览", "BPM 分析", "响度分析", "开始分析"} {
		if b, ok := tt.Find(name); !ok || b.X < 0 || b.Y < 0 || b.X+b.W > 990 || b.Y+b.H > 640 {
			t.Fatal("clipped whole-library control", name, b)
		}
	}
	clickControl(t, tt, "并发分析数量")
	tt.Advance(time.Second)
	clickControl(t, tt, "4 首")
	tt.Advance(time.Second)
	clickControl(t, tt, "开始分析")
	eventually(t, tt, func() bool { return !app.scanning.Peek() && app.choices.EchoAnalysisWorkers == 4 })
	if err = db.QueryRow("SELECT count(*) FROM local_track_loudness WHERE track_id IN (2,3)").Scan(&n); err != nil || n != 2 {
		t.Fatal("missing whole-library write", err, n)
	}
	if err = db.QueryRow("SELECT bpm,integrated_lufs FROM tracks JOIN local_track_loudness ON track_id=id WHERE id=3").Scan(&bpm, &lufs); err != nil || bpm < 119.9 || bpm > 120.1 || lufs >= -5 || lufs < -35 {
		t.Fatal("missing analysis for the unimported song", err, bpm, lufs)
	}
	if app.counts.Peek().All != 1 || app.choices.EchoScope != "liked/" {
		t.Fatal("whole-library analysis imported songs or overwrote the remembered scope")
	}
	if app.parallel.Peek() != parallel || app.current.Peek() != editor || editor.track().Title != "未保存标题" {
		t.Fatal("analysis affected other tools or the draft")
	}
}
