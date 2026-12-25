package echo

import (
	"context"
	"testing"

	"meikotag/internal/analysis"
)

// This path had no earlier writer. Compare two separately requested metrics
// with the combined commit on identical inputs, excluding decoding and reset.
func BenchmarkAnalysisCommit(b *testing.B) {
	for _, mode := range []string{"separate", "combined"} {
		b.Run(mode, func(b *testing.B) {
			src, db, _ := analysisFixture(b, false)
			if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
				b.Fatal(err)
			}
			a, err := newAnalyzer(src, Scope{}, AnalysisOptions{BPM: true, Loudness: true})
			if err != nil {
				b.Fatal(err)
			}
			defer a.Close()
			ctx := b.Context()
			result := analysis.Result{BPM: 120, Confidence: .95, Loudness: &analysis.Loudness{Integrated: -16, Peak: .85}}
			result.Loudness.Momentary[540] = 100
			a.measure = func(context.Context, string, target) (analysis.Result, error) { return result, nil }
			commit := func(bpm, loud bool) {
				item, e := a.lookup(ctx, a.db, "7")
				if e != nil {
					b.Fatal(e)
				}
				item.bpm, item.loud = bpm, loud
				x, y, _, e := a.one(ctx, item)
				if e != nil || x != bpm || y != loud {
					b.Fatal(x, y, e)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				if mode == "combined" {
					commit(true, true)
				} else {
					commit(true, false)
					commit(false, true)
				}
				b.StopTimer()
				if _, err = db.Exec("BEGIN; UPDATE tracks SET bpm=NULL; DELETE FROM local_track_loudness_cache; DELETE FROM local_track_loudness; COMMIT;"); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
