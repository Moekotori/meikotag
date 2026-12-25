package uiapp

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestEchoSidebar(t *testing.T) {
	isolatedEchoRoot(t)
	t.Setenv("ECHO_GPUI_DB", "")
	t.Setenv("ECHO_GPUI_PROFILE_ROOT", "")
	a, tt := newTestView(t, tempWave(t))
	tt.SetTitleBar(ui.TitleBar{Height: 43, Right: 138})
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	for _, width := range []float32{1600, 1160, 990} {
		tt.Resize(width, 640)
		if width == 990 {
			a.c.Post(func() {
				a.mode.Set(advancedMode)
				a.lastEcho.Set(true)
			})
		}
		tt.Advance(time.Second)
		if tt.HasExactText("分析 ECHO 全库") {
			t.Fatal("duplicate whole-library shortcut in the title bar")
		}
		bottom := float32(43)
		for _, name := range []string{"ECHO 曲库", "浏览曲库", "全库分析", "补全艺人头像"} {
			b, ok := tt.Find(name)
			if !ok || b.X < 0 || b.X+b.W > 216 || b.Y < bottom || b.Y+b.H > 500 || b.W <= 0 {
				t.Fatal("missing or misplaced sidebar control", width, name, b)
			}
			bottom = b.Y + b.H
		}
		if width == 990 {
			if !tt.HasExactText("上次导入") || !tt.HasExactText("补全头像") {
				t.Fatal("missing compact text labels")
			}
			captureWorkbench(t, tt, "echo-sidebar-compact")
		}
		clickControl(t, tt, "全库分析")
		tt.Advance(time.Second)
		if !tt.HasExactText("分析整个 ECHO 曲库") {
			t.Fatal("missing sidebar shortcut", width)
		}
		clickControl(t, tt, "取消")
		tt.Advance(time.Second)
		clickControl(t, tt, "浏览曲库")
		eventually(t, tt, func() bool { return a.openEcho.Peek() && tt.HasText("导入到曲库") })
		tt.Advance(time.Second)
		clickControl(t, tt, "取消")
		tt.Advance(time.Second)
	}
}

func TestWelcomeEchoDiscovery(t *testing.T) {
	root := isolatedEchoRoot(t)
	t.Setenv("ECHO_GPUI_DB", "")
	t.Setenv("ECHO_GPUI_PROFILE_ROOT", "")
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return tt.HasText("未找到本机曲库") })
	if !tt.HasText("选择曲库文件") {
		t.Fatal("missing manual fallback")
	}
	clickControl(t, tt, "分析 ECHO 全库")
	eventually(t, tt, func() bool { return tt.HasText("请点「浏览」") })
	if start, ok := tt.AccessNamed("开始分析"); !ok || !start.Disabled || !tt.HasText("浏览") {
		t.Fatal("empty library must offer manual selection and disable start", tt.Texts())
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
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
	tt.Resize(1600, 900)
	tt.SetScale(1.6)
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "echo-whole-home")
	clickControl(t, tt, "分析 ECHO 全库")
	eventually(t, tt, func() bool {
		start, ok := tt.AccessNamed("开始分析")
		return ok && !start.Disabled && tt.HasText(path)
	})
	if !tt.HasExactText("分析整个 ECHO 曲库") || a.openEcho.Peek() || a.scanning.Peek() {
		t.Fatal("should go directly to whole-library confirmation", tt.Texts())
	}
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "echo-whole-confirm")
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	if a.echoAnalysis.Peek() != nil || a.scanning.Peek() || a.counts.Peek().All != 0 {
		t.Fatal("cancelled shortcut should leave the workspace empty")
	}
	clickControl(t, tt, "ECHO Steam")
	eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
	if a.echoStart.Path != path {
		t.Fatal(a.echoStart)
	}

}
