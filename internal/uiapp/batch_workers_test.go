package uiapp

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"meikotag/internal/match"
)

func TestTrackPoolOrderAndLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		workers := (job{batchPanel: batchPanel{scope: match.OnlyLyrics}, source: webSource}).concurrency()
		if workers != defaultParallel || (job{output: "folder"}).concurrency() != 1 {
			t.Fatal("unexpected fanout", workers)
		}
		var current, peak atomic.Int32
		var order []int
		runTracks(t.Context(), 37, workers, func(ctx context.Context, i int) int {
			n := current.Add(1)
			defer current.Add(-1)
			for prev := peak.Load(); n > prev && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
			}
			// The first result deliberately arrives after the rest of the window.
			if i == 0 {
				time.Sleep(time.Second)
			} else {
				time.Sleep(time.Millisecond)
			}
			return i
		}, func(i, value int) bool {
			if value != i || i != len(order) {
				t.Errorf("out of order slot %d, value %d", i, value)
			}
			order = append(order, value)
			return true
		})
		if len(order) != 37 || int(peak.Load()) != workers || current.Load() != 0 {
			t.Fatal(order, peak.Load(), current.Load())
		}
	})
}

func TestTrackPoolCancelDrainsCommits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var started atomic.Int32
		var committed []int
		runTracks(ctx, 1000, 3, func(ctx context.Context, i int) bool {
			started.Add(1)
			switch i {
			case 0:
				<-ctx.Done()
				return false
			case 1:
				return true
			case 2:
				time.Sleep(time.Millisecond)
				cancel()
				return true
			default:
				<-ctx.Done()
				return false
			}
		}, func(i int, wrote bool) bool {
			if wrote {
				committed = append(committed, i)
			}
			return true
		})
		if !slices.Equal(committed, []int{1, 2}) || started.Load() > 6 {
			t.Fatal("lost completed writes or continued scheduling", committed, started.Load())
		}
	})
}

func TestTrackPoolStopOnReportFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var started, drained atomic.Int32
		runTracks(t.Context(), 1000, 2, func(ctx context.Context, i int) int {
			started.Add(1)
			if i == 0 {
				time.Sleep(time.Millisecond)
			} else {
				<-ctx.Done()
			}
			return i
		}, func(i, v int) bool {
			drained.Add(1)
			return false
		})
		// While the collector handles item 0 its worker can already be
		// waiting on item 2. Both remaining workers then block on ctx.
		if n := started.Load(); n < 2 || n > 3 || drained.Load() != n {
			t.Fatal("did not drain exactly the in-flight tracks", started.Load(), drained.Load())
		}
	})
}
