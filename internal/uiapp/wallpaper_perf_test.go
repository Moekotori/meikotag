//go:build meiko_wallperf && windows

package uiapp

import (
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

// Run via tools/wallpaper-perf.ps1. A persistent renderer models real
// damage tracking; Tester.Image would allocate a fresh frame for every draw.
func TestWallpaperFrames(t *testing.T) {
	a := &App{appearance: newAppearance(func(string) string { return "" })}
	w := a.appearance.wall
	data, _ := assets.ReadFile("assets/sleeve.webp")
	img := decode(data, 2560)
	if img == nil {
		t.Fatal("fixture")
	}
	w.image.Set(img)
	tt := ui.NewTester(func() {
		a.c = ui.Current()
		a.applyTheme()
		w.surface = ui.NewMemo(a.wallSurface)
		ui.Column().Style(root).Children(func() {
			a.background(false)
			ui.ScrollView().Style(grow, s.Width(960), a.wallFill(wallPage, paper)).Children(func() {
				for i := range 96 {
					ui.Row().Style(s.Height(56), s.NoShrink(true), s.Padding(0, 15), s.Gap(16), rowline).Children(func() {
						ui.Text(strconv.Itoa(i + 1)).Style(caption)
						ui.Text("背景测试 · MeikoTag").Style(label)
						ui.Spacer()
						ui.Text("03:45").Style(caption)
					})
				}
			})
		})
	}, 1600, 900)
	defer tt.Close()
	tt.SetScale(1.6)
	tt.Advance(time.Second)
	var renderer ui.WallpaperRaster
	defer renderer.Release()
	proc := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	var counters struct {
		size, faults  uint32
		peak, current uintptr
		rest          [10]uintptr
	}
	counters.size = uint32(unsafe.Sizeof(counters))
	measure := func(name string, fn func(int)) {
		var ms, after runtime.MemStats
		var elapsed []time.Duration
		for i := range 16 {
			if i == 4 {
				runtime.ReadMemStats(&ms)
			}
			start := time.Now()
			fn(i)
			damage := renderer.Draw(tt)
			if i >= 4 {
				elapsed = append(elapsed, time.Since(start))
				if damage == 0 {
					t.Fatal("empty frame", name, i)
				}
			}
		}
		runtime.ReadMemStats(&after)
		slices.Sort(elapsed)
		ok, _, err := proc.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
		if ok == 0 {
			t.Fatal(err)
		}
		t.Logf("%s median %v max %v %.1f KiB/frame working set %.1f MiB peak %.1f MiB", name, elapsed[6], elapsed[11], float64(after.TotalAlloc-ms.TotalAlloc)/12288, float64(counters.current)/1048576, float64(counters.peak)/1048576)
	}
	scroll := func(i int) { tt.Scroll(ui.Point{X: 450, Y: 430}, 0, 32) }
	measure("scroll", scroll)
	change := func(f func(*wallpaperOptions, int)) func(int) {
		return func(i int) { a.c.Post(func() { v := w.options.Peek(); f(&v, i); w.options.Set(v) }); tt.Frame() }
	}
	measure("ui", change(func(v *wallpaperOptions, i int) { v.UIOpacity = 55 + i }))
	measure("image", change(func(v *wallpaperOptions, i int) { v.Opacity = 80 + i }))
	measure("blur", change(func(v *wallpaperOptions, i int) { v.Blur = 1 + i }))
	measure("blur-scroll", scroll)
}
