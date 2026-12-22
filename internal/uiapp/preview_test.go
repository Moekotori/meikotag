package uiapp

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func eventually(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out, UI = %v", tt.Texts())
}

// Optional native-rendered screenshot pass. Test data lives in a private
// library and this test never writes to any track.
func TestPreview(t *testing.T) {
	out := os.Getenv("MEIKOTAG_PREVIEW")
	if out == "" {
		t.Skip("set MEIKOTAG_PREVIEW to a directory")
	}
	db, e := library.Open(filepath.Join(t.TempDir(), "preview.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	app := New(db, nil)
	tt := ui.NewTester(app.View, 1600, 900)
	scale := float32(1.6)
	if os.Getenv("MEIKOTAG_PREVIEW_1X") == "1" {
		scale = 1
	}
	tt.SetScale(scale)
	defer tt.Close()
	shot := func(name string) {
		t.Helper()
		tt.MoveTo(ui.Point{X: 14, Y: 14})
		tt.Advance(time.Second)
		f, e := os.Create(filepath.Join(out, name+".png"))
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = png.Encode(f, tt.Image()); e != nil {
			t.Fatal(e)
		}
	}
	eventually(t, tt, func() bool { return !app.loading.Peek() })
	if os.Getenv("MEIKOTAG_ECHO_PREVIEW") == "1" {
		eventually(t, tt, func() bool { return tt.HasText("ECHO GPUI") })
		if err := tt.Click("ECHO GPUI"); err != nil {
			t.Fatal(err)
		}
		eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
		tt.Advance(time.Second)
		if err := tt.Click("导入到曲库"); err != nil {
			t.Fatal(err)
		}
		eventually(t, tt, func() bool { return !app.scanning.Peek() && app.current.Peek() != nil })
		if len(app.current.Peek().echo) == 0 {
			t.Fatal("missing ECHO link")
		}
		tt.Advance(9 * time.Second)
		app.c.Post(func() { app.tab.Set("echo") })
		until := time.Now().Add(350 * time.Millisecond)
		for time.Now().Before(until) {
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		shot("echo-library")
		return
	}
	shot("welcome")
	if path := os.Getenv("MEIKOTAG_FILES"); path != "" {
		var tracks []media.Summary
		for _, dir := range filepath.SplitList(path) {
			entries, _ := os.ReadDir(dir)
			for _, file := range entries {
				if !media.Supported(file.Name()) {
					continue
				}
				summary, err := media.Probe(filepath.Join(dir, file.Name()))
				if err != nil {
					continue
				}
				tracks = append(tracks, summary)
				if len(tracks) >= 32 {
					break
				}
			}
		}
		if e = db.Put(tracks); e != nil {
			t.Fatal(e)
		}
		app.c.Post(func() { app.refresh(0, true) })
		eventually(t, tt, func() bool { return app.current.Peek() != nil && len(app.thumbs.live) > 0 })
		until := time.Now().Add(390 * time.Millisecond)
		for time.Now().Before(until) {
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		shot("editor")
		if err := tt.Focus("编辑曲名"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEnd)
		tt.Type(" (Live)")
		if err := tt.Focus("编辑艺术家"); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEnd)
		tt.Type(" feat. 海風")
		shot("draft")
		clickControl(t, tt, "查看修改")
		tt.Advance(time.Second)
		clickControl(t, tt, "还原 曲名")
		shot("review")
		clickControl(t, tt, "还原 艺术家")
		clickControl(t, tt, "还原所选")
		tt.Advance(time.Second)
		tt.Key(ui.Cmd, ui.KeyA)
		if app.selectAll.Peek() {
			shot("selected")
			tt.Resize(940, 580)
			tt.SetScale(1)
			shot("selected-compact")
			tt.Key(0, ui.KeyEscape)
			tt.Resize(1600, 900)
			tt.SetScale(scale)
			tt.Frame()
		}
		if e := tt.Click("歌词"); e != nil {
			t.Fatal(e)
		}
		shot("lyrics")
		if e := tt.Click("详细编辑"); e != nil {
			t.Fatal(e)
		}
		eventually(t, tt, func() bool { return app.studio.Peek() != nil })
		d := app.studio.Peek()
		app.c.Post(func() {
			examples := []string{"A blue train passes the afternoon sea", "Clouds in the glass, and your smile", "The wind carries us farther", "Let's leave our tickets in summer", "Across the bay, the tide is just right", "One more stop, an unmarked beach"}
			for i, v := range examples {
				if i >= len(d.book.Cues) {
					break
				}
				d.book.Cues[i].Translation = v
				if i != 3 {
					_ = d.book.Segment(i, true, 0)
				}
			}
			d.selectRow(0, true, false)
			d.mark(true, true)
		})
		tt.Frame()
		shot("studio")
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type("the")
		shot("find")
		tt.Key(0, ui.KeyEscape)
		if e := tt.Click("逐字"); e != nil {
			t.Fatal(e)
		}
		shot("words")
		tt.SetScale(1)
		tt.Resize(990, 640)
		tt.Frame()
		shot("words-compact")
		app.c.Post(func() { app.studio.Set(nil); app.player.seek(0) })
		tt.Frame()
		tt.SetScale(1)
		tt.Resize(1120, 740)
		tt.Frame()
		if e := tt.Click("标签"); e != nil {
			t.Fatal(e)
		}
		shot("compact")
		tt.Resize(990, 640)
		app.c.Post(func() { app.settings.Set(true) })
		tt.Frame()
		shot("settings-compact")
		app.c.Post(func() { app.settings.Set(false) })
		tt.Advance(time.Second)
		tt.Resize(1600, 900)
		tt.SetScale(scale)
		tt.Frame()
		if e := tt.Click("ECHO 曲库"); e != nil {
			t.Fatal(e)
		}
		for range 6 {
			time.Sleep(10 * time.Millisecond)
			tt.Frame()
		}
		shot("echo")
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		app.c.Post(func() { app.openEcho.Set(false); previewMatch(app, match.All) })
		tt.Frame()
		shot("match")
		app.c.Post(func() { app.popMatch.Set(nil); app.settings.Set(true) })
		tt.Frame()
		shot("settings")
		app.c.Post(func() { app.settings.Set(false) })
		tt.MoveTo(ui.Point{X: 12, Y: 17})
		app.c.Post(func() { app.popMatch.Set(nil); app.appearance.mode.Set("dark"); app.applyTheme() })
		tt.Frame()
		shot("dark")
	}
	if n := tt.Untracked(); len(n) > 0 {
		t.Logf("untracked: %.650s", n)
	}
}
