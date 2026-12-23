package uiapp

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestThemeMotion(t *testing.T) {
	a, tt := newTestView(t)
	v := a.appearance
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click("偏好设置")
	tt.Advance(time.Second)
	click("主题与背景")
	tt.Advance(time.Second)
	page := func() byte { return tt.Image().RGBAAt(8, 400).R }
	light := page()
	click("深色")
	tt.Advance(32 * time.Millisecond)
	mid := page()
	if mid >= light || mid <= a.c.Theme().Background.R || mid != v.frame.Peek().theme.Background.R {
		t.Fatalf("page did not follow the displayed palette: %d -> %d", light, mid)
	}
	click("明亮")
	if got := page(); got < mid || got >= light {
		t.Fatalf("interrupted fade jumped from %d to %d", mid, got)
	}
	tt.Advance(themeDuration)
	if page() != light || v.frame.Peek().theme != a.c.Theme() {
		t.Fatal("old animation overrode the last choice")
	}
	click("海盐泡泡")
	tt.Advance(32 * time.Millisecond)
	mid = page()
	tt.Advance(themeDuration)
	if got := page(); got >= mid || mid >= light || !tt.HasText(hexColor(a.c.Theme().Accent)) {
		t.Fatalf("gradient or accent did not follow preset: %d -> %d -> %d", light, mid, got)
	}
	tt.SetDark(false)
	click("跟随系统")
	tt.SetDark(true)
	tt.Advance(32 * time.Millisecond)
	if d := v.frame.Peek().dark; d <= 0 || d >= 1 {
		t.Fatalf("system appearance skipped transition: %v", d)
	}
	tt.SetReduceMotion(true)
	tt.Frame()
	if v.frame.Peek().theme != a.c.Theme() || !v.frame.Peek().theme.Dark {
		t.Fatal("reduced motion did not finish the transition")
	}
	click("明亮")
	if v.frame.Peek().theme != a.c.Theme() || v.frame.Peek().dark != 0 {
		t.Fatal("reduced motion must switch immediately")
	}
}

func TestThemeGradientPixels(t *testing.T) {
	// Compare the scaled background with the original two full-size fills.
	for _, p := range presets {
		if _, ok := gradients[p.id]; !ok {
			continue
		}
		for _, dark := range []float32{0, 1} {
			w := p.wash(dark)
			v := appearance{frame: ui.NewSignal(themeFrame{wash: w})}
			tt := ui.NewTester(func() {
				ui.Column().Style(s.Width(640), s.Height(360)).Children(v.gradientLayer)
				ui.Box().Style(s.Width(640), s.Height(360)).Draw(func(g *ui.Painter, b ui.Rect) { w.draw(g, b, 0) })
			}, 640, 720)
			img := tt.Image()
			tt.Close()
			for i, c := range img.Pix[:360*img.Stride] {
				delta := int(c) - int(img.Pix[i+360*img.Stride])
				if delta < -2 || delta > 2 {
					t.Fatalf("%s dark=%v byte %d differs by %d", p.id, dark, i, delta)
				}
			}
		}
	}
}
