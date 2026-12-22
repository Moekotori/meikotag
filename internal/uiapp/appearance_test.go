package uiapp

import (
	"image"
	"image/color"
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
	if v := w.options.Peek(); v.Opacity != 100 || v.UIOpacity != 76 || !v.Unified || v.Brightness != 92 || v.effectName() != "清晰自然" {
		t.Fatalf("unexpected initial effect %+v", v)
	}
	click("统一透明度")
	if w.options.Peek().Unified {
		t.Fatal("failed to switch to separate surfaces")
	}
	click("可视化保护")
	if !w.options.Peek().Protect {
		t.Fatal("missing visual protection")
	}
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
	if err := tt.Focus("调节壁纸透明度"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyLeft)
	if w.options.Peek().Opacity != 99 {
		t.Fatal("image opacity not set")
	}
	click("效果预设")
	click("沉浸")
	if v := w.options.Peek(); v.Opacity != 99 || v.UIOpacity != 56 || !v.Unified {
		t.Fatalf("bad preset %+v", v)
	}
	click("重置背景参数")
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

func TestWallpaperSurface(t *testing.T) {
	v := defaultWall()
	check := func(expected [wallParts]float32) {
		t.Helper()
		got := v.surface().alpha
		for i, a := range expected {
			if delta := got[i] - a; delta < -.00001 || delta > .00001 {
				t.Fatalf("opacity for %d got %v want %v", i, got, expected)
			}
		}
	}
	check([wallParts]float32{.76, 0, 0, 0, 0, .2128, 0})
	v.Opacity = 0
	v.UIOpacity = 50
	v.Unified = false
	check([wallParts]float32{0, .31, .37, .34, .39, .27, .1})
	v.Protect = true
	v.UIOpacity = 0
	check([wallParts]float32{0, .2232, 0, .52, .2808, .1944, .072})
	v.Unified = true
	check([wallParts]float32{.36, 0, 0, .552, .36, .1008, 0})
	for _, effect := range wallEffects {
		effect.apply(&v)
		if v.effectName() != effect.name || v.Opacity != 0 {
			t.Fatal(effect.name)
		}
	}
	check([wallParts]float32{})
	old := newWallpaper(`{"Opacity":25,"Panel":38,"Brightness":100}`).options.Peek()
	if old != defaultWall() {
		t.Fatalf("legacy defaults: %+v", old)
	}
	tuned := newWallpaper(`{"Opacity":63,"Panel":24,"Brightness":78}`).options.Peek()
	if tuned.Opacity != 63 || tuned.UIOpacity != 24 || tuned.Unified || tuned.Brightness != 78 {
		t.Fatalf("legacy tuning: %+v", tuned)
	}
}

// Sample the rendered pixels, including partially transparent input, so
// merging layers cannot silently change group opacity or the theme scrim.
func TestWallpaperPixels(t *testing.T) {
	a := &App{appearance: newAppearance(func(string) string { return "" })}
	w := a.appearance.wall
	img := image.NewNRGBA(image.Rect(0, 0, 65, 47))
	for y := range 47 {
		for x := range 65 {
			img.SetNRGBA(x, y, color.NRGBA{210, 80, 32, 150})
		}
	}
	w.image.Set(ui.NewBitmap(img))
	tt := ui.NewTester(func() {
		a.c = ui.Current()
		a.applyTheme()
		w.surface = ui.NewMemo(a.wallSurface)
		ui.Column().Style(root).Children(func() { a.background(false) })
	}, 96, 64)
	defer tt.Close()
	for i, tc := range []struct{ brightness, opacity, scrim, blur int }{
		{92, 100, 76, 0}, {150, 63, 24, 0}, {0, 100, 0, 0}, {78, 0, 42, 0},
		{120, 85, 100, 0}, {100, 100, 0, 3}, {70, 70, 40, 6},
	} {
		a.c.Post(func() {
			v := defaultWall()
			v.Brightness, v.Opacity, v.UIOpacity, v.Blur = tc.brightness, tc.opacity, tc.scrim, tc.blur
			v.Fit = fits[i%len(fits)]
			w.options.Set(v)
		})
		tt.Advance(time.Second)
		base := a.c.Theme().Background
		expected := func(src, paper byte) int {
			v := float64(paper) + (float64(src)-float64(paper))*150/255
			if tc.brightness <= 100 {
				v *= float64(tc.brightness) / 100
			} else {
				v += (255 - v) * float64(tc.brightness-100) / 100
			}
			return int(float64(paper) + (v-float64(paper))*float64(tc.opacity*(100-tc.scrim))/10000 + 0.5)
		}
		got := tt.Image().RGBAAt(48, 32)
		for _, diff := range []int{int(got.R) - expected(210, base.R), int(got.G) - expected(80, base.G), int(got.B) - expected(32, base.B)} {
			if diff < -2 || diff > 2 {
				t.Fatalf("case %d: got %v on %v, channel error %d", i, got, base, diff)
			}
		}
	}
}
