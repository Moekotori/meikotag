package uiapp

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type precisionCatalog struct {
	*match.Client
	calls       atomic.Int32
	alternative bool
}

func (c *precisionCatalog) SearchBatch(ctx context.Context, q match.Query, scope string, threshold int) match.Result {
	c.calls.Add(1)
	remote := q
	remote.Title = "Wavez"
	x := match.Candidate{ID: "7", Source: match.LRCLib, Query: remote, Score: match.Compare(q, remote), Lyrics: "[00:00.10]Wave"}
	return match.Result{List: []match.Candidate{x}, Total: 1, Finished: 1}
}

func (c *precisionCatalog) SearchWith(ctx context.Context, q match.Query, scope string, opt match.Options, retry *match.Result, update func(match.Result)) match.Result {
	r := c.SearchBatch(ctx, q, scope, 0)
	if c.alternative {
		y := r.List[0]
		y.Title, y.ID, y.Lyrics = "Waver", "8", "[00:01.10]Another"
		y.Score = match.Compare(q, y.Query)
		r.List = append(r.List, y)
	}
	if update != nil {
		update(r)
	}
	return r
}

func thresholdView(t *testing.T) (*App, *ui.Tester, *precisionCatalog, job) {
	t.Helper()
	path := tempWave(t)
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Waves"}, "ARTIST": {"Seaside"}, "ALBUM": {"Tide"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	t.Cleanup(a.shutdown)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	c := &precisionCatalog{Client: match.NewClient()}
	a.online = c
	a.auto.Set(true)
	a.threshold.Set(81)
	j := job{batchPanel: batchPanel{targets: sliceSet([]int64{a.active.Peek()}), scope: match.OnlyLyrics}, source: webSource, threshold: 81, emptyOnly: true, backup: true}
	return a, tt, c, j
}

func TestMatchRiskAndProgress(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	var p *matchPanel
	a.c.Post(func() {
		p = previewMatch(a, match.All)
		local := match.Query{Title: "Yellow", Artist: "Coldplay", Album: "Parachutes", Millis: 15000}
		remote := local
		remote.Millis = 269208
		c := match.Candidate{Source: match.ITunes, ID: "long", Query: remote, Score: match.Compare(local, remote), Tags: media.Tags{"TITLE": {"Yellow"}}}
		p.query, p.lastQuery = local, local
		p.title.Set(local.Title)
		p.artist.Set(local.Artist)
		p.selected.Set(candidateKey(c))
		p.detail.Set(&match.Resolved{Candidate: c})
		p.result.Set(&match.Result{List: []match.Candidate{c}, Total: 4, Finished: 4, Problems: []string{"MusicBrainz · HTTP 503"}, Reports: []match.SourceReport{{Name: match.MusicBrainz, Error: "HTTP 503"}, {Name: match.ITunes}, {Name: match.LRCLib}, {Name: match.NetEase}}})
		a.threshold.Set(50) // duration conflicts still block low custom thresholds
		a.selectDefaults(p)
	})
	tt.Advance(time.Second)
	if !tt.HasText("成功 3 · 失败 1") || p.chosen.PeekLen() != 0 || !strings.Contains(p.reason.Peek(), "时长") {
		t.Fatal("unsafe default", p.reason.Peek(), p.chosen.PeekKeys(), tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.dirty.PeekLen() != 0 || a.popMatch.Peek() != p {
		t.Fatal("unchecked conflict was applied")
	}
	clickControl(t, tt, "应用 曲名")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.current.Peek().track().Title != "Yellow" || a.dirty.PeekLen() != 1 {
		t.Fatal("manual choice was lost")
	}
	if got := sourceProgress(match.Result{Finished: 3, Total: 4}); got != "成功 3 · 失败 0 · 等待 1" {
		t.Fatal(got)
	}
}

func TestThresholdSettingsPersist(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	if a.threshold.Peek() != match.DefaultThreshold {
		t.Fatal(a.threshold.Peek())
	}
	clickControl(t, tt, "偏好设置")
	tt.Advance(time.Second)
	clickControl(t, tt, "选择最低匹配度")
	clickControl(t, tt, "80%")
	if a.threshold.Peek() != 80 {
		t.Fatal(a.threshold.Peek())
	}
	if err := tt.Focus("调节最低匹配度"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyLeft)
	if a.threshold.Peek() != 79 {
		t.Fatal("slider did not follow preset in single-point steps", a.threshold.Peek())
	}
	tt.Key(0, ui.KeyRight)
	if a.threshold.Peek() != 80 {
		t.Fatal("slider did not return to 80", a.threshold.Peek())
	}
	a.shutdown()
	again := New(a.db, nil)
	defer again.shutdown()
	if again.threshold.Peek() != 80 {
		t.Fatal("restarted", again.threshold.Peek())
	}
}

func TestRecheckCurrentCandidates(t *testing.T) {
	a, tt, c, _ := thresholdView(t)
	a.startMatch(match.OnlyLyrics)
	eventually(t, tt, func() bool { return a.popMatch.Peek() != nil && a.popMatch.Peek().detail.Peek() != nil })
	p := a.popMatch.Peek()
	if p.detail.Peek().Candidate.Score.Total != 80 || !strings.Contains(p.reason.Peek(), "81%") || a.dirty.PeekLen() != 0 {
		t.Fatal(p.reason.Peek(), p.detail.Peek())
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "选择最低匹配度")
	clickControl(t, tt, "80%")
	if c.calls.Load() != 1 || a.popMatch.Peek() != nil || a.current.Peek().track().Tags.First("LYRICS") != "[00:00.10]Wave" {
		t.Fatal("did not reuse cached result", c.calls.Load(), a.popMatch.Peek(), a.dirty.PeekLen())
	}
}

func TestManualBatchPreview(t *testing.T) {
	a, tt, c, j := thresholdView(t)
	c.alternative = true
	a.previewBatch(j)
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	plan := a.plan.Peek()
	if plan.rows[0].ready() || !strings.HasPrefix(plan.rows[0].note, reviewPrefix) {
		t.Fatal(plan.rows[0].note)
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "待手选 1")
	clickControl(t, tt, "手选匹配")
	eventually(t, tt, func() bool { return a.popMatch.Peek() != nil && a.popMatch.Peek().detail.Peek() != nil })
	tt.Advance(time.Second)
	clickControl(t, tt, "Waver")
	eventually(t, tt, func() bool { d := a.popMatch.Peek().detail.Peek(); return d != nil && d.Candidate.ID == "8" })
	if a.popMatch.Peek().chosen.PeekLen() != 0 {
		t.Fatal("below-threshold review must require an explicit field choice")
	}
	clickControl(t, tt, "应用 歌词")
	clickControl(t, tt, "应用所选  ·  1 项")
	if a.popMatch.Peek() != nil || a.plan.Peek() != plan || !plan.rows[0].selected || plan.rows[0].proposal.Tags.First("LYRICS") != "[00:01.10]Another" || a.dirty.PeekLen() != 0 {
		t.Fatal("manual choice did not stay in preview", plan.rows[0].note)
	}
	tt.Frame()
	if plan.reviewLeft.Peek() != 0 || plan.focus.Peek() != 0 || !tt.HasText("已手选") {
		t.Fatal("review did not return to the selected rows", tt.Texts())
	}
}

func TestManualBatchReport(t *testing.T) {
	a, tt, c, j := thresholdView(t)
	a.runJob(j)
	eventually(t, tt, func() bool { return a.report.Peek() != nil && !a.writing.Peek() })
	report := a.report.Peek()
	if report.Skipped != 1 || report.ToReview != 1 || report.Written != 0 || report.Failed != 0 {
		t.Fatal(report)
	}
	saved, err := a.db.LastBatch(t.Context())
	if err != nil || saved.ToReview != 1 {
		t.Fatal(saved, err)
	}
	items, err := a.db.ReportPage(t.Context(), report.Started, library.Skipped, 0)
	if err != nil || len(items) != 1 || !strings.HasPrefix(items[0].Note, reviewPrefix) {
		t.Fatal(items, err)
	}
	eventually(t, tt, func() bool { _, ok := tt.Find("手选 Waves"); return ok })
	tt.Advance(time.Second)
	// Even if a later setting would accept this item, explicit review
	// must not auto-apply it or modify a different active editor.
	a.threshold.Set(80)
	clickControl(t, tt, "手选 Waves")
	eventually(t, tt, func() bool { return a.popMatch.Peek() != nil && a.popMatch.Peek().detail.Peek() != nil })
	if a.dirty.PeekLen() != 0 {
		t.Fatal("automatic write during manual review")
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "应用所选  ·  1 项")
	if a.report.Peek() != report || a.popMatch.Peek() != nil || a.drafts[items[0].ID].patch.Tags.First("LYRICS") != "[00:00.10]Wave" || c.calls.Load() != 2 {
		t.Fatal("manual result not staged", items, c.calls.Load(), a.dirty.PeekLen())
	}
	original, err := media.Read(items[0].Path)
	if err != nil || original.HasLyrics {
		t.Fatal("unconfirmed change on disk", err)
	}
}

func TestBatchAtConfiguredThreshold(t *testing.T) {
	a, tt, _, j := thresholdView(t)
	j.threshold = 80
	a.runJob(j)
	eventually(t, tt, func() bool { return a.report.Peek() != nil && !a.writing.Peek() })
	r := a.report.Peek()
	if r.Written != 1 || r.Skipped != 0 || r.Failed != 0 {
		t.Fatal(r)
	}
}

func TestSkipUnmatchableNetworkRequests(t *testing.T) {
	c := &precisionCatalog{Client: match.NewClient()}
	a := &App{online: c}
	j := job{batchPanel: batchPanel{scope: match.OnlyLyrics}, hideEcho: true, source: webSource, threshold: 96}
	for _, track := range []media.Summary{
		{Title: "Waves", Millis: 195000},
		{Title: "Waves", Artist: "Sea"},
		{Path: "Sea - Waves.flac", Millis: 195000},
	} {
		p, e := a.propose(t.Context(), media.Record{Summary: track}, j)
		if e != nil || p.matched || !p.patch.Empty() || !strings.HasPrefix(p.note, reviewPrefix) || c.calls.Load() != 0 {
			t.Fatal(track, p, e, c.calls.Load())
		}
	}
}
