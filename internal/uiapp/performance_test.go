package uiapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

func TestSavedRowAndStaleReopen(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return !a.querying.Peek() && !a.scanning.Peek() && a.current.Peek() != nil })
	e := a.current.Peek()
	id := e.record.ID
	first := a.pages[id]
	seq := a.querySeq
	if first == nil {
		t.Fatal("missing page")
	}
	a.c.Post(func() {
		a.set(e, "TITLE", []string{"新曲"})
		a.set(e, "LYRICS", []string{"当前歌词"})
		a.save()
	})
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.current.Peek() != nil && a.current.Peek() != e })
	saved := a.current.Peek().record
	if seq != a.querySeq || first != a.pages[id] || first.data.Peek()[id] != saved.Summary || saved.Title != "新曲" || a.counts.Peek().Lyrics != 0 {
		t.Fatal("save rebuilt list or left stale summary", seq, a.querySeq, a.counts.Peek())
	}
	// Even a caller holding the last verified record must see a subsequent
	// external change, including its new stamp and the changed sort field.
	external, _, err := media.Save(t.Context(), saved, media.Patch{Tags: media.Tags{"TITLE": {"来自外部编辑器的新标题"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a.c.Post(func() { a.loader.cached = &saved; a.load(id) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().record.Stamp == external.Stamp })
	if a.current.Peek().record.Title != external.Title || first.data.Peek()[id].Title != external.Title || sameSortValue("title", saved.Summary, external.Summary) {
		t.Fatal("stale record reused or reordered row suppressed")
	}
}

func TestTypingKeepsFrozenDraft(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	e := a.current.Peek()
	id := e.record.ID
	var original draft
	a.c.Post(func() {
		a.set(e, "LYRICS:YRC", []string{"line"})
		a.set(e, "ARTIST", []string{"one", "two"})
		a.set(e, "TITLE", []string{"A"})
		original = a.drafts[id]
		a.set(e, "TITLE", []string{"AB"})
		a.set(e, "TITLE", []string{"ABC"})
	})
	tt.Frame()
	latest := a.drafts[id]
	if len(a.past) != 3 || original.patch.Tags.First("TITLE") != "A" || latest.patch.Tags.First("TITLE") != "ABC" || !latest.hasLyrics || e.initialLyricKey() != "LYRICS:YRC" {
		t.Fatal("typing snapshot", len(a.past), latest)
	}
	e.patch.Tags["ARTIST"][0] = "local"
	if latest.patch.Tags.First("ARTIST") != "one" || original.patch.Tags.First("ARTIST") != "one" {
		t.Fatal("mutable value leaked into history")
	}
	a.c.Post(func() { a.draftHistory(false) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek() != e })
	if a.drafts[id].patch.Tags.First("TITLE") != "" || a.drafts[id].patch.Tags.First("ARTIST") != "one" {
		t.Fatal("undo lost previous fields")
	}
	a.c.Post(func() { a.draftHistory(true) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().track().Title == "ABC" })
}

func TestDeferredSidecarsAndThumbnails(t *testing.T) {
	file := tempWave(t)
	path := strings.TrimSuffix(file, filepath.Ext(file)) + ".lrc"
	if err := os.WriteFile(path, []byte("[00:01]岸"), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	e := a.current.Peek()
	if e.sidecarCtx == nil || len(e.sidecars.Peek()) > 0 {
		t.Fatal("sidecar requested from tags tab")
	}
	a.c.Post(func() {
		for i := range 24 {
			stop := a.thumbs.enqueue(artKey{path: file, stamp: media.Stamp{Size: int64(i)}}, ui.NewSignal[*ui.Bitmap](nil))
			stop()
		}
		a.tab.Set("lyrics")
	})
	tt.Frame()
	if len(a.thumbs.pending) != 0 || a.thumbs.running != 0 {
		t.Fatal("hidden rows retained")
	}
	eventually(t, tt, func() bool { return len(e.sidecars.Peek()) == 1 })
	if e.sidecarCtx != nil || e.sidecars.Peek()[0] != path {
		t.Fatal(e.sidecars.Peek())
	}
}
