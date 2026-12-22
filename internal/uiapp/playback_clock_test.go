package uiapp

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPlaybackCadence(t *testing.T) {
	view := playbackView{scale: 1.5}
	check := func(ms, length int64, preview *lyricPreview, want int64) {
		t.Helper()
		if delay := view.delay(ms, length, 400, preview); delay != time.Duration(want)*time.Millisecond {
			t.Fatalf("view %+v, at %d: got %v, want %dms", view, ms, delay, want)
		}
	}
	check(0, 226000, nil, 250)
	check(0, 72000, nil, 120)
	check(0, 1000, nil, 40)
	check(957, 226000, nil, 43)
	check(121, 226000, &lyricPreview{edges: []int64{101, 121, 170, 400}}, 49)
	view.precise = true
	check(50, 226000, nil, 40)
	view.from, view.to = 500, 3000
	check(2980, 226000, nil, 20)
	view.hidden = true
	check(500, 226000, nil, 2500)
	view.to = 0
	check(500, 226000, nil, 0)
}

func TestScrubAndGuide(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	tt.Advance(time.Second)
	bar, ok := tt.Find("试听进度")
	if !ok {
		t.Fatal("missing slider")
	}
	from, to := bar.Center(), bar.Center()
	to.X += bar.W / 4
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	preview := a.player.dragMS.Peek()
	if preview <= 500 || a.player.ms.Peek() != 0 {
		t.Fatal("drag committed before release", preview, a.player.ms.Peek())
	}
	tt.ReleaseButton(to, 0)
	if a.player.ms.Peek() != preview || a.player.dragMS.Peek() != -1 {
		t.Fatal("drag failed to commit")
	}
	clickControl(t, tt, "预览歌词")
	clickControl(t, tt, "收起预览")
	if a.tab.Peek() != "tags" {
		t.Fatal("lost inspector tab")
	}
	tt.SetSystemMenus(false)
	clickControl(t, tt, "使用指南")
	tt.Advance(time.Second)
	clickControl(t, tt, "全选当前结果")
	if !a.selectAll.Peek() {
		t.Fatal("guide command failed")
	}
	tt.Key(0, ui.KeyEscape)
	if a.selectAll.Peek() {
		t.Fatal("selection did not clear")
	}
	if b, _ := tt.Find("试听进度"); b.Y != bar.Y {
		t.Fatal("selection shifted playback bar")
	}
}

func TestPlaybackReleasesDecoder(t *testing.T) {
	if os.Getenv("MEIKOTAG_PLAYBACK_TEST") != "1" {
		t.Skip("opt into a silent audio output check")
	}
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	p := a.player
	tt.Advance(time.Second)
	clickControl(t, tt, "播放或暂停")
	eventually(t, tt, func() bool { return p.playing.Peek() && p.position() > 0 })
	tt.SetWindowHidden(true)
	frozen := p.ms.Peek()
	eventually(t, tt, func() bool { return p.position() > frozen+35 })
	if p.stop != nil || p.ms.Peek() != frozen {
		t.Fatal("hidden window still ticking")
	}
	tt.SetWindowHidden(false)
	tt.Frame()
	if p.stop == nil || p.ms.Peek() <= frozen {
		t.Fatal("did not resync on show")
	}
	clickControl(t, tt, "播放或暂停")
	if p.playing.Peek() || p.player == nil {
		t.Fatal("short pause did not keep stream")
	}
	a.c.Post(func() { p.seek(350) })
	tt.Frame()
	tt.Advance(6 * time.Second)
	if p.player != nil || p.offEnd != nil || p.stop != nil || p.ms.Peek() != 350 {
		t.Fatal("paused decoder retained or position lost")
	}
	clickControl(t, tt, "播放或暂停")
	eventually(t, tt, func() bool { return p.playing.Peek() && p.position() >= 350 })
	a.c.Post(func() { p.seek(910) })
	tt.Frame()
	tt.SetWindowHidden(true)
	eventually(t, tt, func() bool { return p.ended })
	if p.player != nil || p.offEnd != nil || p.playing.Peek() || p.stop != nil {
		t.Fatal("decoder survived end")
	}
}
