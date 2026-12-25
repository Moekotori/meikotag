package uiapp

import (
	"context"
	"strings"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

// A previous low threshold must not hide a song from stricter review.
// Keep the catalog deterministic and use the real queue and completion store.
func TestBatchThresholdRechecksCompletedTracks(t *testing.T) {
	a, _, c, j := thresholdView(t)
	ctx := t.Context()
	run := func() jobReport {
		return a.execute(ctx, j, func(string) {}, func(int64) {})
	}
	j.threshold = 80
	if report := run(); report.Written != 1 || report.ToRepair != 0 || report.Issue != "" {
		t.Fatal(report)
	}
	if report := run(); report.Skipped != 1 || c.calls.Load() != 1 {
		t.Fatal("repeated identical search", report, c.calls.Load())
	}
	j.threshold = 81
	p, err := a.makePlan(ctx, planOptions{ids: []int64{a.active.Peek()}, batch: &j})
	if err != nil || len(p.rows) != 1 || !strings.HasPrefix(p.rows[0].note, reviewPrefix) || p.rows[0].selected {
		t.Errorf("higher threshold did not request review in preview: calls=%d err=%v", c.calls.Load(), err)
	}
	if report := run(); report.ToReview != 1 || report.Written != 0 || c.calls.Load() != 3 {
		t.Fatalf("higher threshold reused the old completion: calls=%d report=%+v", c.calls.Load(), report)
	}
}

type missingSourceCatalog struct {
	*match.Client
	mode string
}

func (c *missingSourceCatalog) SearchBatch(_ context.Context, q match.Query, _ string, _ int) match.Result {
	found := q
	found.Album = "Recovered"
	other := match.Candidate{ID: "1", Source: match.ITunes, Query: found, Score: match.Compare(q, found), Tags: media.Tags{"ALBUM": {found.Album}}}
	switch c.mode {
	case "offline":
		return match.Result{List: []match.Candidate{other}, Problems: []string{"LRCLIB · timeout"},
			Reports: []match.SourceReport{{Name: match.ITunes, Count: 1}, {Name: match.LRCLib, Error: "timeout"}}}
	case "empty":
		return match.Result{Reports: []match.SourceReport{{Name: match.LRCLib}}}
	}
	x := match.Candidate{ID: "2", Source: match.LRCLib, Query: q, Score: match.Compare(q, q), Lyrics: "fixture"}
	return match.Result{List: []match.Candidate{other, x}}
}

func TestBatchEmptyResultsAndSourceFailure(t *testing.T) {
	path, j := sampleJob(t, 1)
	ctx := t.Context()
	db := reviewOpen(t, path)
	c := &missingSourceCatalog{Client: match.NewClient(), mode: "empty"}
	a := &App{ctx: ctx, db: db, online: c}
	run := func() jobReport { return a.execute(ctx, j, func(string) {}, func(int64) {}) }
	if r := run(); r.ToReview != 1 || r.Failed != 0 || r.Written != 0 {
		t.Errorf("no hit must remain accessible for manual matching: %+v", r)
	}
	row, err := db.Track(1)
	if err != nil {
		t.Fatal(err)
	}
	track, err := media.Read(row.Path)
	if err != nil {
		t.Fatal(err)
	}
	track.ID = row.ID
	track, receipt, err := media.Save(ctx, track, media.Patch{ChangeCover: true, Cover: solidPreview(t, 64, 25)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.RecordSave(track.Summary, receipt); err != nil {
		t.Fatal(err)
	}
	j.scope = match.All
	j.options.Routes = match.Routes{Tags: match.ITunes, Lyrics: match.LRCLib}
	c.mode = "offline"
	r := run()
	if r.Failed != 1 || r.Skipped != 0 || r.Written != 0 {
		t.Fatalf("explicit source error was not retryable: %+v", r)
	}
	rows, err := db.ReportPage(ctx, r.Started, library.Failed, 0)
	if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Note, "timeout") {
		t.Fatal(rows, err)
	}
	j.previous, j.retry = r.BatchStats, true
	c.mode = "ready"
	if retry := run(); retry.Failed != 0 || retry.Written != 1 || retry.Issue != "" || retry.ToRepair != 0 {
		t.Fatal("retry", retry)
	}
	after, err := media.Read(track.Path)
	if err != nil || after.Album != "Recovered" || after.Tags.First("LYRICS") != "fixture" || !after.SameCover(track.Cover) {
		t.Fatal("recovered content", err, after.Tags)
	}
}
