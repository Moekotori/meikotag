package echo

import (
	"context"
	"iter"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const (
	maxAnalysisProcesses = 16
	MaxAnalysisWorkers   = 2 * maxAnalysisProcesses
)

func (o AnalysisOptions) WorkerCount() int {
	n := o.Workers
	if n <= 0 {
		n = runtime.GOMAXPROCS(0)
	}
	return min(MaxAnalysisWorkers, max(1, n))
}

type outcome struct {
	bpm, loud, uncertain, unmatched bool
	failure                         string
}

func (p *Progress) add(r outcome) {
	p.Seen++
	if r.failure != "" {
		p.Failed++
		p.LastError = r.failure
		return
	}
	if r.bpm {
		p.BPM++
	}
	if r.loud {
		p.Loudness++
	}
	if r.uncertain {
		p.Uncertain++
	}
	if r.unmatched {
		p.Unmatched++
	}
	if !r.bpm && !r.loud && !r.uncertain {
		p.Skipped++
	}
}

// Decode independently. The catalog's single connection serializes the short
// write transactions without waiting for earlier, slower tracks to finish.
func (a *analyzer) run(ctx context.Context, selection iter.Seq2[Ref, error], notify func(Progress)) (Progress, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan target, a.workers)
	results := make(chan outcome, a.workers)
	var wg sync.WaitGroup
	for range a.workers {
		wg.Go(func() {
			for t := range jobs {
				if ctx.Err() != nil {
					return
				}
				bpm, loud, uncertain, err := a.one(ctx, t)
				// A commit that raced with Stop still belongs in the totals.
				if ctx.Err() != nil && !bpm && !loud {
					return
				}
				r := outcome{bpm: bpm, loud: loud, uncertain: uncertain}
				if err != nil {
					r.failure = filepath.Base(t.raw) + " · " + err.Error()
				}
				results <- r
			}
		})
	}
	var sourceErr error
	go func() {
		sourceErr = a.targets(ctx, selection, func(t target) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if t.id == "" || !t.bpm && !t.loud {
				results <- outcome{unmatched: t.id == ""}
				return nil
			}
			select {
			case jobs <- t:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		if sourceErr != nil {
			cancel()
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	var p Progress
	var last time.Time
	for r := range results {
		p.add(r)
		if notify != nil && time.Since(last) >= 180*time.Millisecond {
			notify(p)
			last = time.Now()
		}
	}
	// The producer and every decoder have finished before the catalog closes.
	if sourceErr != nil {
		return p, sourceErr
	}
	return p, ctx.Err()
}
