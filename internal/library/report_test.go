package library

import (
	"fmt"
	"meikotag/internal/media"
	"testing"
)

func TestReportPages(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	var tracks []media.Summary
	for i := range 162 {
		tracks = append(tracks, media.Summary{Path: fmt.Sprintf("Track %d.flac", i)})
	}
	if e := s.Put(tracks); e != nil {
		t.Fatal(e)
	}
	stats := BatchStats{Started: 91, Total: 162}
	for page := range 2 {
		var items []Outcome
		for j := range 81 {
			id := tracks[page*81+j].ID
			state := Written
			if id%2 == 0 {
				state = Skipped
				stats.Skipped++
			} else {
				stats.Written++
			}
			items = append(items, Outcome{ID: id, State: state, Note: "99%"})
			stats.Done++
		}
		if e := s.SaveOutcomes(ctx, stats, items); e != nil {
			t.Fatal(e)
		}
	}
	if saved, e := s.LastBatch(ctx); e != nil || saved != stats {
		t.Fatal(saved, e)
	}
	rows, e := s.ReportPage(ctx, stats.Started, Skipped, 2)
	if e != nil || len(rows) != 17 || rows[0].ID != 130 || rows[0].Note != "99%" {
		t.Fatal(rows, e)
	}
	if e = s.Remove(ctx, []int64{130}); e != nil {
		t.Fatal(e)
	}
	rows, e = s.ReportPage(ctx, stats.Started, Skipped, 2)
	if e != nil || rows[0].ID != 0 {
		t.Fatal(rows, e)
	}
}

func TestManualReviewAcrossReportPages(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	tracks := make([]media.Summary, 2*ReportPageSize+4)
	for i := range tracks {
		tracks[i].Path = fmt.Sprintf("review %d.wav", i)
	}
	if e := s.Put(tracks); e != nil {
		t.Fatal(e)
	}
	items := make([]Outcome, len(tracks))
	for i, v := range tracks {
		note := "已补全"
		if i%2 == 0 {
			note = MatchReviewPrefix + "低于设定"
		}
		items[i] = Outcome{ID: v.ID, State: Skipped, Note: note}
	}
	n := len(tracks)
	stats := BatchStats{Started: 202, Total: n, Done: n, Skipped: n, ToReview: n / 2}
	if err := s.SaveOutcomes(ctx, stats, items); err != nil {
		t.Fatal(err)
	}
	if b, err := s.LastBatch(ctx); err != nil || b != stats {
		t.Fatal(b, err)
	}
	rows, err := s.ReportPage(ctx, 202, MatchReview, 1)
	if err != nil || len(rows) != 2 || rows[0].ID != tracks[n-4].ID || rows[1].ID != tracks[n-2].ID {
		t.Fatal(rows, err)
	}
	ids, err := s.ReportSelection(ctx, 202, MatchReview)
	if err != nil || ids.Len() != n/2 || ids.Index(tracks[1].ID) >= 0 || ids.Index(tracks[n-2].ID) < 0 {
		t.Fatal(ids, err)
	}
	if _, err = s.ReportSelection(ctx, 203, MatchReview); err == nil {
		t.Fatal("accepted stale report")
	}
}
