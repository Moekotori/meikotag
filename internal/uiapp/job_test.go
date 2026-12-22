package uiapp

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type simulatedCatalog struct {
	*match.Client
	mu          sync.Mutex
	seen        []string
	live, peak  atomic.Int32
	fail, first string
	gate        chan struct{}
	delay       time.Duration
}

func (m *simulatedCatalog) SearchBatch(ctx context.Context, q match.Query, scope string, threshold int) match.Result {
	n := m.live.Add(1)
	defer m.live.Add(-1)
	for v := m.peak.Load(); n > v; v = m.peak.Load() {
		if m.peak.CompareAndSwap(v, n) {
			break
		}
	}
	m.mu.Lock()
	m.seen = append(m.seen, q.Title)
	if len(m.seen) == 3 && m.gate != nil {
		close(m.gate)
	}
	m.mu.Unlock()
	if m.gate != nil {
		select {
		case <-ctx.Done():
			return match.Result{}
		case <-m.gate:
		}
		if q.Title != m.first {
			<-ctx.Done()
			return match.Result{}
		}
	}
	if m.delay > 0 {
		select {
		case <-ctx.Done():
			return match.Result{}
		case <-time.After(m.delay):
		}
	}
	if q.Title == m.fail {
		return match.Result{Problems: []string{"test offline"}}
	}
	c := match.Candidate{Source: match.LRCLib, ID: q.Title, Query: q, Score: match.Compare(q, q), Lyrics: "[00:00.100]" + q.Title}
	return match.Result{List: []match.Candidate{c}, Finished: 1, Total: 1}
}
func sampleJob(t *testing.T, n int) (string, job) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sqlite")
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows := make([]media.Summary, n)
	for i := range rows {
		r, err := media.Read(tempWave(t))
		if err != nil {
			t.Fatal(err)
		}
		r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {fmt.Sprintf("Song%d", i)}, "ARTIST": {"Artist"}, "LYRICS:TRANSLATION": {"keep"}}}, false)
		if err != nil {
			t.Fatal(err)
		}
		rows[i] = r.Summary
	}
	if e := db.Put(rows); e != nil {
		t.Fatal(e)
	}
	ids := make([]int64, n)
	for i, r := range rows {
		ids[i] = r.ID
	}
	return path, job{batchPanel: batchPanel{targets: sliceSet(ids), scope: match.OnlyLyrics}, parallel: 3, emptyOnly: true, source: webSource, threshold: 96, backup: true}
}
func runIsolated(t *testing.T, path string, j job, c *simulatedCatalog, stop bool) jobReport {
	t.Helper()
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	a := &App{ctx: t.Context(), db: db, online: c}
	r := a.execute(ctx, j, func(string) {
		if stop {
			cancel()
		}
	}, func(int64) {})
	if r.Issue != "" {
		t.Fatal(r.Issue)
	}
	b, e := db.LastBatch(t.Context())
	if e != nil || b != r.BatchStats {
		t.Fatal("checkpoint", b, r, e)
	}
	return r
}
func TestConcurrentStopResumeRetryAndSkip(t *testing.T) {
	path, j := sampleJob(t, 7)
	c := &simulatedCatalog{Client: match.NewClient(), first: "Song2", gate: make(chan struct{})}
	r := runIsolated(t, path, j, c, true)
	if c.peak.Load() != 3 || r.Done != 1 || r.Written != 1 {
		t.Fatal(c.peak.Load(), r)
	}
	j.previous = r.BatchStats
	c = &simulatedCatalog{Client: match.NewClient(), fail: "Song5"}
	r = runIsolated(t, path, j, c, false)
	if slices.Contains(c.seen, "Song2") || r.Done != 7 || r.Failed != 1 || r.Written != 6 {
		t.Fatal(c.seen, r)
	}
	j.previous, j.retry = r.BatchStats, true
	c = &simulatedCatalog{Client: match.NewClient()}
	r = runIsolated(t, path, j, c, false)
	if !slices.Equal(c.seen, []string{"Song5"}) || r.Written != 7 || r.Failed != 0 {
		t.Fatal(c.seen, r)
	}
	j.previous, j.retry = library.BatchStats{}, false
	c = &simulatedCatalog{Client: match.NewClient()}
	r = runIsolated(t, path, j, c, false)
	if len(c.seen) != 0 || r.Skipped != 7 {
		t.Fatal("repeated fetch", c.seen, r)
	}
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	x, e := db.Track(1)
	if e != nil {
		t.Fatal(e)
	}
	original, e := media.Read(x.Path)
	if e != nil || original.Tags.First("LYRICS:TRANSLATION") != "keep" || original.Tags.First("LYRICS") != "[00:00.100]Song0" {
		t.Fatal(e, original.Tags)
	}
	updated, receipt, err := media.Save(t.Context(), original, media.Patch{Tags: media.Tags{"LYRICS": nil}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.RecordSave(updated.Summary, receipt); err != nil {
		t.Fatal(err)
	}
	db.Close()
	r = runIsolated(t, path, j, c, false)
	if !slices.Equal(c.seen, []string{"Song0"}) || r.Skipped != 6 || r.Written != 1 {
		t.Fatal(c.seen, r)
	}
	j.force = true
	c = &simulatedCatalog{Client: match.NewClient()}
	r = runIsolated(t, path, j, c, false)
	if len(c.seen) != 7 || r.Skipped != 7 {
		t.Fatal(c.seen, r)
	}
}
func TestConcurrentFillThroughput(t *testing.T) {
	path, j := sampleJob(t, 8)
	j.force = true
	// Same starting tags, no writes on either timed pass.
	runIsolated(t, path, j, &simulatedCatalog{Client: match.NewClient()}, false)
	for _, n := range []int{1, 4} {
		j.parallel = n
		c := &simulatedCatalog{Client: match.NewClient(), delay: 18 * time.Millisecond}
		begin := time.Now()
		r := runIsolated(t, path, j, c, false)
		t.Logf("workers=%d peak=%d elapsed=%v", n, c.peak.Load(), time.Since(begin))
		if r.Done != 8 || r.Failed != 0 || c.peak.Load() > int32(n) || n > 1 && c.peak.Load() < 2 {
			t.Fatal(r, c.peak.Load())
		}
	}
}
func TestConcurrentPreviewDraftAndRestart(t *testing.T) {
	path, j := sampleJob(t, 6)
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a := New(db, nil)
	c := &simulatedCatalog{Client: match.NewClient(), delay: 12 * time.Millisecond}
	a.online = c
	tt := ui.NewTester(a.View, 1490, 948)
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.current.Peek() != nil })
	a.c.Post(func() { a.previewBatch(j) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	p := a.plan.Peek()
	if len(p.rows) != 6 || c.peak.Load() != 3 {
		t.Fatal("preview workers", len(p.rows), c.peak.Load())
	}
	for i, r := range p.rows {
		if !r.selected || r.filled == "" || r.original.ID != int64(i+1) {
			t.Fatalf("%d %s %s", i, r.note, r.problem)
		}
	}
	p.rows[0].omitted = map[string]bool{"LYRICS": true}
	if p.rows[0].approvedProfile() != "" {
		t.Fatal("partial marked complete")
	}
	p.rows[0].omitted = nil
	a.c.Post(func() { a.acceptPlan(p) })
	eventually(t, tt, func() bool { return a.dirty.PeekLen() == 6 })
	if err := a.journal.flush(); err != nil {
		t.Fatal(err)
	}
	d, err := db.ReadDraft(t.Context(), 1)
	if err != nil || d.Profile != j.profile() {
		t.Fatal(d.Profile, err)
	}
	tt.Close()
	db.Close()
	r := runIsolated(t, path, job{batchPanel: batchPanel{targets: j.targets, drafts: true}}, c, false)
	if r.Written != 6 || r.Failed != 0 {
		t.Fatal(r)
	}
	db, err = library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c = &simulatedCatalog{Client: match.NewClient()}
	a = &App{ctx: t.Context(), db: db, online: c}
	p, err = a.makePlan(t.Context(), planOptions{ids: slices.Collect(j.targets.ids), batch: &j})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.seen) > 0 {
		t.Fatal("duplicate requests", c.seen)
	}
	for _, row := range p.rows {
		if row.selected || row.note != "已补全 · 文件未变" {
			t.Fatal(row.note, row.problem)
		}
	}
	if saved, e := db.LastBatch(t.Context()); e != nil || saved != r.BatchStats {
		t.Fatal("preview erased prior report", e)
	}
}
