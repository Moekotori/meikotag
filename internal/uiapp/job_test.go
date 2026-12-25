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
	"strings"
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
	if !slices.Equal(c.seen, []string{"Song0"}) || r.Skipped != 6 || r.Written != 1 || r.ToRepair != 0 {
		t.Fatal(c.seen, r)
	}
	j.force = true
	c = &simulatedCatalog{Client: match.NewClient()}
	r = runIsolated(t, path, j, c, false)
	slices.Sort(c.seen)
	want := []string{"Song0", "Song1", "Song2", "Song3", "Song4", "Song5", "Song6"}
	if !slices.Equal(c.seen, want) || r.Skipped != len(want) || r.Written != 0 {
		rows, err := reviewOpen(t, path).ReportPage(t.Context(), r.Started, library.AnyState, 0)
		t.Fatalf("forced searches=%v report=%+v rows=%+v err=%v", c.seen, r, rows, err)
	}
}

func TestForceRematchOnlyFillsEmptyFields(t *testing.T) {
	ctx := t.Context()
	path, j := sampleJob(t, 1)
	db := reviewOpen(t, path)
	track, err := db.Track(1)
	if err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(track.Path)
	if err != nil {
		t.Fatal(err)
	}
	r.ID = track.ID
	r, receipt, err := media.Save(ctx, r, media.Patch{Tags: media.Tags{
		"LYRICS": {"original"}, "LYRICS:WORD": {"word"}, "LYRICS:ROMANIZATION": {"reading"},
	}, ChangeCover: true, Cover: solidPreview(t, 64, 25)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.RecordSave(r.Summary, receipt); err != nil {
		t.Fatal(err)
	}
	c := &simulatedCatalog{Client: match.NewClient()}
	a := &App{ctx: ctx, db: db, online: c}
	for _, scope := range []string{match.OnlyLyrics, match.OnlyCover} {
		j.scope, j.force = scope, false
		if !match.Covered(scope, r) {
			t.Fatal("fixture missing", scope)
		}
		c.seen = nil
		if p, err := a.propose(ctx, r, j); err != nil || len(c.seen) != 0 || !p.patch.Empty() {
			t.Fatal("regular fill", scope, c.seen, p.note, err)
		}
		if err := db.MarkFilled(ctx, r, j.profile()); err != nil {
			t.Fatal(err)
		}
		j.force = true
		p, err := a.makePlan(ctx, planOptions{ids: []int64{track.ID}, batch: &j})
		if err != nil || len(p.rows) != 1 || p.rows[0].selected || p.rows[0].problem != "" || !p.rows[0].proposal.Empty() || !slices.Equal(c.seen, []string{"Song0"}) {
			t.Fatal("forced preview", scope, c.seen, err)
		}
		c.seen = nil
		report := a.execute(ctx, j, func(string) {}, func(int64) {})
		if !slices.Equal(c.seen, []string{"Song0"}) || report.Skipped != 1 || report.Written != 0 || report.Failed != 0 || report.Issue != "" {
			t.Fatal("forced fill", scope, c.seen, report)
		}
	}
	after, err := media.Read(r.Path)
	if err != nil || r.FileKey != after.FileKey || r.Revision != after.Revision || r.Stamp != after.Stamp {
		t.Fatal("existing lyrics or artwork changed", err)
	}
}

func TestConcurrentFillThroughput(t *testing.T) {
	path, j := sampleJob(t, maxParallel)
	j.force = true
	// Same starting tags, no writes on the timed passes.
	runIsolated(t, path, j, &simulatedCatalog{Client: match.NewClient()}, false)
	for _, n := range []int{1, 4, defaultParallel, maxParallel} {
		j.parallel = n
		c := &simulatedCatalog{Client: match.NewClient(), delay: 18 * time.Millisecond}
		begin := time.Now()
		r := runIsolated(t, path, j, c, false)
		t.Logf("workers=%d peak=%d elapsed=%v", n, c.peak.Load(), time.Since(begin))
		if r.Done != maxParallel || r.Failed != 0 || c.peak.Load() > int32(n) || n > 1 && c.peak.Load() < 2 {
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
func TestStopFromStatusAndContinueAfterReopening(t *testing.T) {
	path, _ := sampleJob(t, 7)
	open := func(c *simulatedCatalog) (*App, *ui.Tester) {
		db, err := library.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		a := New(db, nil)
		a.online = c
		tt := ui.NewTester(a.View, 1130, 720)
		eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && a.ids.Peek().Len() == 7 })
		tt.Advance(time.Second)
		return a, tt
	}
	first := &simulatedCatalog{Client: match.NewClient(), first: "Song2", gate: make(chan struct{})}
	a, tt := open(first)
	a.c.Post(func() { a.toggleAll() })
	tt.Frame()
	tt.Advance(time.Second)
	clickControl(t, tt, "批量补全")
	tt.Advance(time.Second)
	if !tt.Checked("跳过已补全") || a.parallel.Peek() != defaultParallel {
		t.Fatal("new jobs should skip completed tracks and use the default concurrency")
	}
	clickControl(t, tt, "仅歌词")
	clickControl(t, tt, "确认写入")
	eventually(t, tt, func() bool { return strings.Contains(a.status.Peek(), "已写入 1") })
	clickControl(t, tt, "停止")
	eventually(t, tt, func() bool { return a.report.Peek() != nil && !a.writing.Peek() })
	rows, err := a.db.ReportPage(t.Context(), a.report.Peek().Started, library.Pending, 0)
	if err != nil || len(rows) != 6 {
		t.Fatal("pending page", len(rows), err)
	}
	for _, row := range rows {
		if row.State != library.Pending || row.Title == "Song2" {
			t.Fatal(row)
		}
	}
	if r := a.report.Peek(); r.Written != 1 || r.Done != 1 || r.Total != 7 || first.peak.Load() < 2 {
		t.Fatal(r, first.peak.Load())
	}
	tt.Close()
	a.db.Close()
	next := &simulatedCatalog{Client: match.NewClient()}
	a, tt = open(next)
	defer a.db.Close()
	defer tt.Close()
	if a.resumeCount != 6 || a.initErr != nil {
		t.Fatal("incorrect startup hint", a.resumeCount, a.initErr)
	}
	a.c.Post(a.reopenReport)
	eventually(t, tt, func() bool { return a.report.Peek() != nil })
	tt.Advance(time.Second)
	clickControl(t, tt, "继续未完成项")
	tt.Advance(time.Second)
	if a.prompt.Peek() == nil {
		t.Fatal("missing review")
	}
	clickControl(t, tt, "继续未完成项")
	eventually(t, tt, func() bool { return a.report.Peek() != nil && a.report.Peek().Done == 7 })
	if slices.Contains(next.seen, "Song2") || len(next.seen) != 6 || a.report.Peek().Written != 7 {
		t.Fatal(next.seen, a.report.Peek())
	}
}
