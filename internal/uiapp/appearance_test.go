package uiapp

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestThemeContrast(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range presets {
		if seen[p.id] {
			t.Fatal(p.id)
		}
		seen[p.id] = true
		for _, dark := range []bool{true, false} {
			for _, custom := range []s.Color{{}, rgb(0xffffff), rgb(0), rgb(0xffdd44)} {
				v := p.theme(dark, custom)
				if contrast(v.Accent, v.AccentText) < 4.5 || contrast(v.Focus, v.Background) < 4.5 || contrast(v.Focus, v.SurfacePressed) < 4.5 {
					t.Errorf("low contrast in %s dark=%t custom=%s", p.name, dark, hexColor(custom))
				}
			}
		}
	}
}

func TestAppearance(t *testing.T) {
	app, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return app.current.Peek() != nil && !app.scanning.Peek() })
	original := app.current.Peek()
	v := app.appearance
	w := v.wall
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	shot := func(name string) {
		t.Helper()
		if dir := os.Getenv("MEIKO_THEME_PREVIEW"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	tt.Resize(990, 640)
	click("偏好设置")
	click("主题与背景")
	if tile, ok := tt.Find("海盐泡泡"); !ok || tile.W < 120 {
		t.Fatalf("compressed preset: %+v", tile)
	}
	click("海盐泡泡")
	click("深色")
	if !app.c.Theme().Dark || v.preset.Peek().id != "tidalGlass" || app.current.Peek() != original {
		t.Fatal("theme selection lost")
	}
	shot("compact")
	click("自定义强调色")
	if err := tt.Focus("Hue"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !v.accent.Peek().IsSet() {
		t.Fatal("accent did not change")
	}
	click("恢复主题色")
	if v.accent.Peek().IsSet() {
		t.Fatal("accent was not cleared")
	}
	click("跟随系统")
	tt.SetDark(false)
	tt.Frame()
	if app.c.Theme().Dark || app.c.Theme().Accent != rgb(v.preset.Peek().light.accent) {
		t.Fatal("system palette did not change")
	}
	path, err := filepath.Abs("assets/sleeve.webp")
	if err != nil {
		t.Fatal(err)
	}
	app.c.Post(func() { app.loadWallpaper(path) })
	eventually(t, tt, func() bool { return w.image.Peek() != nil })
	click("适应")
	if w.options.Peek().Fit != "适应" {
		t.Fatal("fit not applied")
	}
	if err := tt.Focus("调节模糊"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	if w.options.Peek().Blur != 1 {
		t.Fatal("blur not applied")
	}
	click("重置背景参数")
	if w.options.Peek().Blur != 0 || w.options.Peek().Path != path {
		t.Fatal("reset lost selection")
	}
	click("显示背景")
	if w.options.Peek().Enabled || w.image.Peek() != nil {
		t.Fatal("background still shown")
	}
	click("显示背景")
	eventually(t, tt, func() bool { return w.image.Peek() != nil })
	old := w.image.Peek()
	app.c.Post(func() { app.loadWallpaper(filepath.Join(t.TempDir(), "missing.jpg")) })
	eventually(t, tt, func() bool { return !w.loading.Peek() })
	if w.image.Peek() != old || w.options.Peek().Path != path {
		t.Fatal("failed decode cleared image")
	}
	click("填充")
	click("樱粉奶霜")
	tt.Advance(time.Second * 5)
	if os.Getenv("MEIKO_THEME_PREVIEW") != "" {
		tt.Resize(1600, 900)
		tt.SetScale(1.6)
		tt.Advance(time.Second)
		shot("gallery")
	}
	click("完成")
	shot("editor")
	app.c.Post(func() {
		v.accent.Set(rgb(0x217B79))
		app.applyTheme()
		app.saveAppearanceSoon()
	})
	tt.Frame()
	app.shutdown()
	next := New(app.db, nil)
	tt2 := ui.NewTester(next.View, 990, 640)
	defer tt2.Close()
	eventually(t, tt2, func() bool { return next.appearance.wall.image.Peek() != nil })
	if next.appearance.preset.Peek().id != "sakuraMilk" || next.appearance.mode.Peek() != "system" || next.c.Theme().Accent != rgb(0x217B79) || next.appearance.wall.options.Peek() != w.options.Peek() {
		t.Fatal("appearance lost")
	}
	next.c.Post(func() { next.loadWallpaper(path); next.removeWallpaper() })
	tt2.Frame()
	if next.appearance.wall.image.Peek() != nil || next.appearance.wall.options.Peek().Path != "" {
		t.Fatal("background not cleared")
	}
}

func TestAppearanceFallback(t *testing.T) {
	a := newAppearance(func(string) string { return "???" })
	if a.mode.Peek() != "light" || a.preset.Peek() != &presets[0] || a.accent.Peek().IsSet() || a.wall.options.Peek() != defaultWall() {
		t.Fatal("invalid preferences must fall back")
	}
}
