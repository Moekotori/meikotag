package uiapp

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestReviewRemoveAndRedo(t *testing.T) {
	p, q := tempWave(t), tempWave(t)
	alt, err := os.ReadFile(q)
	if err != nil {
		t.Fatal(err)
	}
	alt[166] = 55
	if err = os.WriteFile(q, alt, 0600); err != nil {
		t.Fatal(err)
	}
	st := time.Unix(1688812345, 0)
	for _, name := range []string{p, q} {
		if err = os.Chtimes(name, st, st); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, p)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	id := a.active.Peek()
	original := a.current.Peek().record
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"draft for first song"}}})
	a.draftHistory(false)
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 0 && a.current.Peek() != nil && len(a.future) == 1 })
	if err = a.journal.flush(); err != nil {
		t.Fatal(err)
	}
	a.remove([]int64{id})
	eventually(t, tt, func() bool { return a.prompt.Peek() != nil })
	if err = tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() && a.ids.Peek().Len() == 0 })
	if len(a.future) != 0 {
		t.Fatal("removed song retained in redo history")
	}
	a.importPaths([]string{q})
	eventually(t, tt, func() bool {
		return !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.current.Peek().record.Path == q
	})
	next := a.current.Peek().record
	if id != next.ID {
		t.Fatalf("expected test to reuse the row ID: %d vs %d", id, next.ID)
	}
	t.Logf("same id=%d, different path=%v, same tag revision=%v, same stamp=%v", id, p != q, original.Revision == next.Revision, original.Stamp == next.Stamp)
	a.draftHistory(true)
	eventually(t, tt, func() bool { return a.current.Peek() != nil })
	if a.current.Peek().patch.Tags.First("TITLE") != "" {
		if a.current.Peek().stale {
			t.Fatal("new file was assigned stale draft")
		}
		a.save()
		eventually(t, tt, func() bool { return !a.writing.Peek() })
		got, e := media.Read(q)
		if e != nil {
			t.Fatal(e)
		}
		t.Errorf("redo applied removed song's draft, then save wrote title=%q to a different file without conflict", got.Title)
	}
}

func TestReviewRecoveredFilter(t *testing.T) {
	db := reviewOpen(t, filepath.Join(t.TempDir(), "index.sqlite"))
	first := reviewIndex(t, db, tempWave(t))
	second := reviewIndex(t, db, tempWave(t))
	ch := library.TableChange{ID: second.ID, Stamp: second.Stamp, Revision: second.Revision, Patch: media.Patch{Tags: media.Tags{"TITLE": {"Recovered name"}, "GENRE": {"Jazz"}}}}
	if err := db.StoreEdits(map[int64]library.TableChange{second.ID: ch}, nil); err != nil {
		t.Fatal(err)
	}
	a := New(db, nil)
	defer a.shutdown()
	tt := ui.NewTester(a.View, 2560, 1440)
	defer tt.Close()
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && a.current.Peek().record.ID == first.ID && !a.querying.Peek() && tt.HasText("Recovered name")
	})
	if d := a.drafts[second.ID]; d.view == nil || d.view.Track.Title != "Recovered name" {
		t.Fatal("unexpected list view")
	}
	fields := []organize.Condition{{Field: "TITLE", Op: "is", Value: "Recovered name"}, {Field: "GENRE", Op: "is", Value: "Jazz"}}
	for _, c := range fields {
		p, e := (organize.Filter{Rows: []organize.Condition{c}}).Compile()
		if e != nil {
			t.Fatal(e)
		}
		matched := false
		e = a.fieldSource().walk(t.Context(), a.ids.Peek(), p.NeedsTags(), func(r media.Summary, tags media.Tags, e error) error {
			if r.ID == second.ID && p.Match(r, tags) {
				matched = true
			}
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
		if !matched {
			t.Errorf("row displayed recovered title but %s=%q did not match the same draft", c.Field, c.Value)
		}
	}
}

func TestReviewSidecarFieldCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.raw")
	if err := os.WriteFile(path, bytes.Repeat([]byte{192, 0, 0, 64, 0, 0}, 800), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r.ID = 9
	r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"GENRE": {"Jazz"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	reader := library.NewFieldReader()
	_, tags, err := reader.Checked(t.Context(), r.Summary)
	if err != nil || tags.First("GENRE") != "Jazz" {
		t.Fatal(err, tags)
	}
	next, _, err := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"GENRE": {"Rock"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, got, err := reader.Checked(t.Context(), next.Summary)
	if err != nil {
		t.Fatal(err)
	}
	if got.First("GENRE") != "Rock" {
		t.Errorf("after sidecar save genre=%q, active filter still read %q", next.Tags.First("GENRE"), got.First("GENRE"))
	}
}

func TestReviewDuplicateTitleAfterSave(t *testing.T) {
	db := reviewOpen(t, filepath.Join(t.TempDir(), "index.sqlite"))
	one := reviewIndex(t, db, tempWave(t))
	two := reviewIndex(t, db, tempWave(t))
	for i, r := range []media.Record{one, two} {
		title := []string{"Other", "Shared"}[i]
		updated, rec, e := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {title}}}, true)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.RecordSave(updated.Summary, rec); e != nil {
			t.Fatal(e)
		}
	}
	a := New(db, nil)
	defer a.shutdown()
	tt := ui.NewTester(a.View, 2560, 1440)
	defer tt.Close()
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && !a.querying.Peek() && a.current.Peek().record.ID == one.ID && tt.HasText("Shared") && a.pages[one.ID] != nil
	})
	old := a.current.Peek()
	a.set(old, "TITLE", []string{"Shared"})
	a.save()
	eventually(t, tt, func() bool {
		return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.current.Peek().record.Title == "Shared"
	})
	_, peers, e := db.DisplayPage(t.Context(), []int64{one.ID, two.ID})
	if e != nil || len(peers) != 2 {
		t.Fatal(e, peers)
	}
	if pg := a.pages[one.ID]; pg != nil && len(pg.peers) != 2 {
		t.Errorf("two titles became identical after save: visible page has %d peer paths, requery has %d", len(pg.peers), len(peers))
	}
}

func TestReviewUndoBPM(t *testing.T) {
	root := isolatedEchoRoot(t)
	p, q := tempWave(t), tempWave(t)
	a, tt := newTestView(t, p, q)
	defer a.shutdown()
	a.EnableEchoNotifications()
	defer a.CloseEchoNotifications()
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && a.ids.Peek().Len() == 2 && !a.scanning.Peek() && !a.querying.Peek()
	})
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"title only"}}})
	a.save()
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && !a.writing.Peek() && a.current.Peek().receipt.Backup != ""
	})
	r, rec := a.current.Peek().record, a.current.Peek().receipt
	if r.Tags.First("BPM") != "" {
		t.Fatal("invalid fixture")
	}
	a.active.Set(a.ids.Peek().At(1))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().record.ID != r.ID })
	a.undo(r.ID, rec)
	eventually(t, tt, func() bool { return !a.writing.Peek() })
	restored, e := media.Read(r.Path)
	if e != nil || restored.Title != "" || restored.Tags.First("BPM") != "" {
		t.Fatal(e, restored.Tags)
	}
	v, e := sql.Open("sqlite3", filepath.Join(root, "MeikoTag", "echo-saves-v1.sqlite")+"?mode=ro")
	if e != nil {
		t.Fatal(e)
	}
	defer v.Close()
	var changed bool
	if e = v.QueryRow("SELECT bpm_changed FROM saved JOIN save_facts USING(revision) WHERE path=?", r.Path).Scan(&changed); e != nil {
		t.Fatal(e)
	}
	if changed {
		t.Errorf("undo after switching tracks reported BPM changed even though both versions have no BPM")
	}
}
