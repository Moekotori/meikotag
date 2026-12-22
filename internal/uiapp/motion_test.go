package uiapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

func TestOverviewTimes(t *testing.T) {
	rows := lyrics.LineStarts("[00:00.930]a\n[00:00.000]b\n[00:00.930]c\n[00:00.510]d")
	if got := overviewTimes(rows); !slices.Equal(got, []int64{0, 510, 930}) {
		t.Fatal(got)
	}
	for i := range maxCueTicks * 9 {
		rows = append(rows, int64(1000+i))
	}
	got := overviewTimes(rows)
	if len(got) != maxCueTicks || !slices.IsSorted(got) || got[0] != 0 || got[len(got)-1] != rows[len(rows)-1] {
		t.Fatal("large cue overview must preserve both ends and bound its size")
	}
}

func TestTrackHeaderAndTransport(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Advance(time.Second)
	for _, desc := range []bool{false, true} {
		if err := tt.Click("按曲名排序"); err != nil {
			t.Fatal(err)
		}
		if a.sort.Peek() != "title" || a.desc.Peek() != desc {
			t.Fatal("header sort", a.sort.Peek(), a.desc.Peek())
		}
		eventually(t, tt, func() bool { return !a.querying.Peek() && a.current.Peek() != nil })
	}
	bar, ok := tt.Find("试听进度")
	if !ok {
		t.Fatal("missing seek bar")
	}
	tt.MoveTo(bar.Center())
	tt.Advance(time.Second)
	if a.player.ms.Peek() != 0 || !tt.HasText("00:00.500") {
		t.Fatalf("hover should preview the timestamp without seeking, ms=%d", a.player.ms.Peek())
	}
	tt.ClickAt(bar.Center())
	if ms := a.player.ms.Peek(); ms != 500 {
		t.Fatalf("seek at center = %d", ms)
	}
	tt.Key(0, ui.KeyRight)
	if a.player.ms.Peek() <= 500 {
		t.Fatal("native slider keyboard seek failed")
	}
	tt.MoveTo(ui.Point{X: 12, Y: 12})
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("idle UI is still scheduling animation frames")
	}
}
