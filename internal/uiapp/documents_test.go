package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFinderOpen(t *testing.T) {
	a, tt := newTestView(t)
	paths := []string{tempWave(t), tempWave(t)}
	a.c.Post(func() {
		a.OpenDocument(paths[0])
		a.OpenDocument(paths[1])
	})
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	eventually(t, tt, func() bool { return a.ids.Peek().Len() == 2 && !a.scanning.Peek() })
	if ui.Cmd == ui.Super {
		if keyText("Ctrl+S") != "⌘S" || keyText("Ctrl+M") != ui.ShortcutText(ui.Cmd, matchKey()) || checkModifiers() == ui.Cmd {
			t.Fatal("macOS keyboard mapping")
		}
	}
	third := tempWave(t)
	a.c.Post(func() { a.writing.Set(true); a.OpenDocument(third) })
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if len(a.documents) != 1 {
		t.Fatal("lost Finder request during save")
	}
	a.c.Post(func() { a.writing.Set(false) })
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	eventually(t, tt, func() bool { return a.ids.Peek().Len() == 3 && !a.scanning.Peek() })
}

func TestDesktopLyricDocuments(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.loading.Peek() })
	current := a.current.Peek()
	assertSave := func(d *lyricDesk, name string) {
		t.Helper()
		_, actions := a.macMenuItems(a.workspaceKeys(d), d)
		for _, item := range actions {
			if item.Accelerator == "Cmd+S" && item.Label == name {
				return
			}
		}
		t.Fatalf("missing Mac save action %s", name)
	}
	assertSave(nil, "保存当前歌曲")
	one := filepath.Join(t.TempDir(), "独立 1.lrc")
	two := filepath.Join(t.TempDir(), "独立 2.lrc")
	for _, path := range []string{one, two} {
		if err := os.WriteFile(path, []byte("[00:00.00]test lyric"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.c.Post(func() {
		a.prompt.Set(&question{title: "请确认", confirm: "完成", run: func() {}})
		a.OpenDocument(one)
		a.OpenDocument(two)
	})
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if len(a.documents) != 2 || a.studio.Peek() != nil {
		t.Fatal("interrupted confirmation")
	}
	a.c.Post(func() { a.prompt.Set(nil) })
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	for _, want := range []string{one, two} {
		eventually(t, tt, func() bool { return a.studio.Peek() != nil })
		d := a.studio.Peek()
		if d.file == nil || d.file.path != want || a.current.Peek() != current || len(a.drafts) > 0 {
			t.Fatal("lyric changed the selected song or opened out of order", want)
		}
		assertSave(d, "另存歌词")
		a.c.Post(d.leave)
		tt.Frame()
		tt.Advance(100 * time.Millisecond)
	}
	if len(a.documents) != 0 {
		t.Fatal("documents remained queued")
	}
}

func TestDesktopLyricExport(t *testing.T) {
	a, tt := newTestView(t)
	file := filepath.Join(t.TempDir(), "导出.lrc")
	callback := 0
	a.c.Post(func() { a.exportLyricFile(file, "[00:01.00]hello", func() { callback++ }) })
	eventually(t, tt, func() bool { return callback > 0 && !a.writing.Peek() })
	if v, e := os.ReadFile(file); e != nil || string(v) != "[00:01.00]hello" || callback != 1 {
		t.Fatal("export", callback, e)
	}
	started := false
	a.c.Post(func() { started = true; a.exportLyricFile(file+".wav", "invalid", func() { callback++ }) })
	eventually(t, tt, func() bool { return started && !a.writing.Peek() })
	if callback != 1 {
		t.Fatal("marked failed export saved")
	}
}
