package uiapp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"meikotag/internal/match"
)

func (j job) networkMatch() bool {
	return !j.drafts && j.scope != "" && j.source != fileSource && j.source != echoSource
}

func (j job) workers() int {
	switch {
	case j.output != "" || len(j.renames) != 0:
		// Exports can compete for the same name. A rename is one transaction.
		return 1
	case j.networkMatch() && (j.scope == match.OnlyTags || j.scope == match.OnlyLyrics):
		return 4
	default:
		return 3
	}
}

// Show completions immediately even when an earlier track is still waiting
// for a provider. Only the persisted report waits for selection order.
func (a *App) trackProgress(ctx context.Context, phase string, total int, showWrites bool) func(bool) {
	var mu sync.Mutex
	var done, written int
	var last time.Time
	return func(wrote bool) {
		mu.Lock()
		defer mu.Unlock()
		done++
		if wrote {
			written++
		}
		if time.Since(last) < 160*time.Millisecond || ctx.Err() != nil {
			return
		}
		last = time.Now()
		status := fmt.Sprintf("%s %s / %s", phase, count(done), count(total))
		if showWrites {
			status += "  ·  已写入 " + count(written) + " 首"
		}
		a.c.Post(func() {
			if ctx.Err() == nil {
				a.status.Set(status)
			}
		})
	}
}

// runTracks owns a fixed pool and a bounded window of ordered result slots.
// Each worker holds at most one open track. The collector alone updates the
// report or preview, even if the first track is the slowest one. Cancellation
// stops admission but still drains results from any completed file swaps.
func runTracks[T any](parent context.Context, n, workers int, work func(context.Context, int) T, collect func(int, T) bool) {
	workers = min(n, workers)
	if workers <= 1 {
		for i := range n {
			if parent.Err() != nil || !collect(i, work(parent, i)) {
				break
			}
		}
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type result struct {
		value   T
		started bool
	}
	window := min(n, 2*workers)
	slots := make([]chan result, window)
	queue := make(chan int, window)
	for i := range slots {
		slots[i] = make(chan result, 1)
		queue <- i
	}
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range queue {
				var r result
				if ctx.Err() == nil {
					r.started = true
					r.value = work(ctx, i)
				}
				slots[i%window] <- r
			}
		})
	}
	for i, sent := 0, window; i < sent; i++ {
		r := <-slots[i%window]
		if r.started && !collect(i, r.value) {
			cancel()
		}
		if sent < n && ctx.Err() == nil {
			queue <- sent
			sent++
		}
	}
	close(queue)
	wg.Wait()
}
