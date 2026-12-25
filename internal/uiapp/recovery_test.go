package uiapp

import (
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestoreDraftAndWorkbench(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.sqlite")
	file := tempWave(t)
	view := func(args ...string) (*App, *ui.Tester) {
		db, err := library.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		a := New(db, args)
		tt := ui.NewTester(a.View, 1490, 948)
		eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
		return a, tt
	}
	a, tt := view(file)
	id := a.active.Peek()
	a.c.Post(func() {
		e := a.current.Peek()
		a.apply(e, media.Patch{Tags: media.Tags{"TITLE": {"draft"}, "LYRICS": {"[00:00.100]live"}}})
		a.openDesk(e)
	})
	eventually(t, tt, func() bool { return a.studio.Peek() != nil })
	a.c.Post(func() { d := a.studio.Peek(); d.setText(0, lyrics.Main, "edited"); d.snapshot() })
	tt.Frame()
	if e := a.journal.flush(); e != nil {
		t.Fatal(e)
	}
	if sheet, pending, err := a.db.RecoveryHint(); err != nil || !sheet || pending != 0 {
		t.Fatal("missing workbench", sheet, pending, err)
	}
	tt.Close()
	a.db.Close()
	a, tt = view()
	defer a.db.Close()
	defer tt.Close()
	if a.current.Peek().track().Title != "draft" || !a.dirty.PeekHas(id) || !a.drafts[id].onDisk {
		t.Fatal("draft lost")
	}
	a.c.Post(a.restoreWorkbench)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil })
	if d := a.studio.Peek(); d.selected().Text != "edited" || d.file != nil {
		t.Fatal("workbench", d.selected())
	}
	tt.Advance(time.Second)
	if e := tt.Click("应用到草稿"); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.dirty.PeekLen() == 0 })
	r, err := media.Read(file)
	if err != nil || r.Title != "draft" || r.Tags.First("LYRICS") != "[00:00.100]edited" {
		t.Fatal(err, r.Tags)
	}
	if e := a.journal.flush(); e != nil {
		t.Fatal(e)
	}
	if sheet, pending, err := a.db.RecoveryHint(); err != nil || sheet || pending != 0 {
		t.Fatal("failed to clear recovery hint", sheet, pending, err)
	}
	if ids, e := a.db.DraftIDs(); e != nil || len(ids) != 0 {
		t.Fatal("failed to clear", ids, e)
	}
}
func TestSameStampConflictingDraft(t *testing.T) {
	path := tempWave(t)
	r, e := media.Read(path)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Alpha"}, "ALBUM": {"First"}}}, false)
	if e != nil {
		t.Fatal(e)
	}
	fi, _ := os.Stat(path)
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.c.Post(func() {
		a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"My own"}, "ALBUM": {"Later"}}})
	})
	tt.Frame()
	if _, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Gamma"}, "ALBUM": {"Final"}}}, false); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path, fi.ModTime(), fi.ModTime()); e != nil {
		t.Fatal(e)
	}
	if stamp, e := media.FileStamp(path); e != nil || stamp != r.Stamp {
		t.Fatal(stamp, e)
	}
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return a.conflict.Peek() != nil && tt.HasText("Gamma") })
	tt.Advance(time.Second)
	clickControl(t, tt, "保留全部草稿")
	if !tt.Checked("曲名") || !tt.Checked("专辑") {
		t.Fatal("conflict fields not selected")
	}
	clickControl(t, tt, "保留全部草稿")
	if e = tt.Click("曲名"); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	if e = tt.Click("按勾选更新草稿"); e != nil {
		t.Fatal(e)
	}
	eventually(t, tt, func() bool { return a.conflict.Peek() == nil && a.current.Peek() != nil && !a.current.Peek().stale })
	if v, e := media.Read(path); e != nil || v.Title != "Gamma" {
		t.Fatal(v.Title, e)
	}
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 0 && !a.writing.Peek() })
	if v, e := media.Read(path); e != nil || v.Title != "My own" || v.Album != "Final" {
		t.Fatal(v.Title, v.Album, e)
	}
}
