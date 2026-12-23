package uiapp

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
)

func TestLargeBatchPreview(t *testing.T) {
	db, err := library.Open(filepath.Join(t.TempDir(), "empty.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Missing files exercise the complete paging path without opening
	// thousands of audio files or contacting any real provider.
	ids := make([]int64, 18492)
	for i := range ids {
		ids[i] = int64(len(ids) - i)
	}
	a := &App{ctx: t.Context(), db: db}
	j := job{batchPanel: batchPanel{scope: match.OnlyLyrics, targets: sliceSet(ids)}, source: webSource}
	p, err := a.makePlan(t.Context(), planOptions{ids: ids, batch: &j})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.rows) != len(ids) || len(p.remaining) != 0 {
		t.Fatal(len(p.rows), len(p.remaining))
	}
	for i := range p.rows {
		if p.rows[i].original.ID != ids[i] || p.rows[i].selected || p.rows[i].note != "已移出曲库" {
			t.Fatalf("incorrect preview at %d", i)
		}
	}
}

func TestStageAndContinuePreview(t *testing.T) {
	path, j := sampleJob(t, 3)
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db, nil)
	c := &simulatedCatalog{Client: match.NewClient()}
	a.online = c
	tt := ui.NewTester(a.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.current.Peek() != nil })
	ids := slices.Collect(j.targets.ids)
	j.targets = sliceSet(ids[:2])
	a.c.Post(func() { a.previewBatch(j) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	first := a.plan.Peek()
	first.rows[1].selected = false
	first.remaining = ids[2:]
	a.c.Post(func() { a.acceptPlan(first) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && a.plan.Peek() != first })
	p := a.plan.Peek()
	if len(p.rows) != 1 || p.rows[0].original.ID != ids[2] || !p.rows[0].selected ||
		a.dirty.PeekLen() != 1 || !a.dirty.PeekHas(ids[0]) || len(c.seen) != 3 {
		t.Fatal("continuation changed the selection or repeated a lookup")
	}
}

func TestPreviewContinuationKeepsHoles(t *testing.T) {
	p, err := newReviewPage(planOptions{ids: []int64{9, 3, 7, 4, 1}, batch: &job{}})
	if err != nil {
		t.Fatal(err)
	}
	p.remaining = []int64{6, 5}
	p.rows[1].original.ID = 3
	p.rows[3].original.ID = 4
	p, err = p.splitPreview()
	if err != nil || !slices.Equal(p.remaining, []int64{9, 7, 1, 6, 5}) ||
		len(p.rows) != 2 || p.rows[0].original.ID != 3 || p.rows[1].original.ID != 4 {
		t.Fatal("lost or repeated a track after preview budget was exhausted", err)
	}
}
