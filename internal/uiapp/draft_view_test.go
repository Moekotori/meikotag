package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func TestDraftListAndCounts(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	e := a.current.Peek()
	id := e.record.ID
	before := library.Counts{All: 1, Missing: 1, Lyrics: 1, Cover: 1}
	after := library.Counts{All: 1}
	if a.counts.Peek() != before {
		t.Fatal(a.counts.Peek())
	}
	a.c.Post(func() {
		a.apply(e, media.Patch{Tags: media.Tags{"TITLE": {"星海明灯"}, "ARTIST": {"夏野"}, "ALBUM": {"月色"}, "LYRICS": {"[00:00.10]风"}}, ChangeCover: true, Cover: Logo()})
	})
	tt.Advance(time.Second)
	if a.counts.Peek() != after {
		t.Fatal("stage", a.counts.Peek())
	}
	if _, ok := tt.Find("勾选 星海明灯"); !ok {
		t.Fatal("stale list label")
	}
	a.c.Post(func() { a.draftHistory(false) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.counts.Peek() == before })
	a.c.Post(func() { a.draftHistory(true) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.counts.Peek() == after })
	for _, name := range []string{"有歌词", "有封面"} {
		clickControl(t, tt, name)
		eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 1 })
		if ui.Untrack(a.filterTitle) != name || ui.Untrack(func() int { return a.navCount(a.filter.Peek()) }) != 1 {
			t.Fatal("draft missing from sidebar", name)
		}
	}
	for _, f := range []string{"lyrics", "cover", "tags", "missingTitle", "missingArtist", "missingAlbum"} {
		a.c.Post(func() { a.filter.Set(f) })
		tt.Frame()
		eventually(t, tt, func() bool { return a.filter.Peek() == f && !a.querying.Peek() && a.ids.Peek().Len() == 0 })
	}
	a.c.Post(func() { a.filter.Set("dirty"); a.search.Set("星海 夏野") })
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 1 && a.current.Peek() != nil })
	if a.active.Peek() != id || a.counts.Peek() != after {
		t.Fatal("query lost draft", a.counts.Peek())
	}
	if err := a.journal.flush(); err != nil {
		t.Fatal(err)
	}
	again := New(a.db, nil)
	v := ui.NewTester(again.View, 1490, 948)
	defer v.Close()
	eventually(t, v, func() bool { return !again.querying.Peek() && again.current.Peek() != nil })
	if again.counts.Peek() != after || again.current.Peek().track().Title != "星海明灯" {
		t.Fatal("recovery", again.counts.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.dirty.PeekLen() == 0 && !a.querying.Peek() })
	if a.counts.Peek() != after || a.ids.Peek().Len() != 0 {
		t.Fatal("save double-counted draft", a.counts.Peek(), a.ids.Peek().Len())
	}
}
