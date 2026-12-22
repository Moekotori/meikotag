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
