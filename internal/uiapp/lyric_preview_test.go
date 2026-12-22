package uiapp

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"meikotag/internal/lyrics"
)

func TestLyricPreviewTiming(t *testing.T) {
	p := newLyricPreview(lyrics.Parse("[offset:100]\n[00:01.10]甲\n[00:01.10]乙\n[00:02.10]\n[00:04.10]丙"))
	if len(p.lines) != 3 || p.lines[0].End != 2000 || p.lines[1].End != 2000 || p.lines[2].End != 0 {
		t.Fatalf("simultaneous lines and pause: %+v", p.lines)
	}
	for _, v := range [][2]int64{{999, -1}, {1000, 1000}, {1999, 1000}, {3500, 2000}, {4000, 4000}, {1200, 1000}} {
		if got := p.at(v[0]); got != v[1] {
			t.Fatalf("at %d: got %d, want %d", v[0], got, v[1])
		}
	}
	p = newLyricPreview(lyrics.Parse("WEBVTT\n\n00:02.000 --> 00:03.000\nB\n\n00:01.000 --> 00:04.000\nA"))
	if len(p.lines) != 2 || p.lines[0].Text != "A" || p.lines[0].End != 4000 || p.at(3500) != 3000 || p.at(4000) != 4000 {
		t.Fatalf("overlapping subtitles: %+v", p)
	}
	p = newLyricPreview(lyrics.Parse("plain\ntext"))
	if len(p.edges) != 0 || len(p.lines) != 2 || p.at(300) != -1 {
		t.Fatalf("untimed preview: %+v", p)
	}
}

func TestLyricPreviewSidecar(t *testing.T) {
	file := tempWave(t)
	var raw strings.Builder
	for i := range 100 {
		fmt.Fprintf(&raw, "[00:00.%03d]第%d句\n", i*10, i)
	}
	if err := os.WriteFile(strings.TrimSuffix(file, ".wav")+".lrc", []byte(raw.String()), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	tt.Resize(990, 640)
	tt.Advance(time.Second)
	if err := tt.Click("预览歌词"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return tt.HasText("第0句") })
	tt.Advance(time.Second)
	if err := tt.Click("第1句"); err != nil {
		t.Fatal(err)
	}
	if a.player.ms.Peek() != 10 {
		t.Fatalf("seek = %d", a.player.ms.Peek())
	}
	a.c.Post(func() { a.player.seek(800) })
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("第80句") || tt.HasText("第0句") {
		t.Fatalf("did not follow: %v", tt.Texts())
	}
	if err := tt.Click("返回编辑"); err != nil {
		t.Fatal(err)
	}
	if a.tab.Peek() != "lyrics" || a.dirty.PeekLen() != 0 || !a.current.Peek().patch.Empty() {
		t.Fatal("preview changed draft")
	}
}
