package echo

import (
	"context"
	"sync/atomic"
	"time"

	"meikotag/internal/analysis"
)

// One decoder per analysis run. Only tracks that already passed the file,
// scope and pending-write checks can rendezvous here. Each occupies one
// existing worker for the entire measurement, including any single retry.
type trackDecoder struct {
	exe       string
	processes chan struct{}
	waiting   [3]chan partner
	failures  [3]atomic.Int32
}

type partner struct {
	path    string
	seconds float64
	reply   chan *analysis.Result
}

func newTrackDecoder(exe string, workers int) *trackDecoder {
	// A pair can use two CPU slots with one process. Keep the same process
	// ceiling when tracks are unmatched or the decoder requires a retry.
	d := &trackDecoder{exe: exe, processes: make(chan struct{}, min(maxAnalysisProcesses, workers))}
	if workers > 1 {
		for i := range d.waiting {
			d.waiting[i] = make(chan partner)
		}
	}
	return d
}

func (d *trackDecoder) acquire(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case d.processes <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (d *trackDecoder) release() { <-d.processes }

func (d *trackDecoder) measure(ctx context.Context, path string, t target) (analysis.Result, error) {
	mode := 0
	switch {
	case t.bpm && t.loud:
		mode = 2
	case t.loud:
		mode = 1
	}
	seconds := t.seconds
	if !t.loud {
		seconds = min(seconds, 90)
	}
	// A minimal FFmpeg build may lack the pipe muxer or metadata filters.
	// Avoid paying for a failed process on every subsequent pair.
	if slot := d.waiting[mode]; slot != nil && seconds > 0 && d.failures[mode].Load() < 2 {
		peer := partner{path: path, seconds: seconds, reply: make(chan *analysis.Result)}
		select {
		case slot <- peer:
			if result := <-peer.reply; result != nil {
				return *result, nil
			}
		case other := <-slot:
			// Avoid making a short track wait for a long one. Duration is
			// only a scheduling hint, never a limit on the loudness meter.
			if max(seconds, other.seconds) <= 1.2*min(seconds, other.seconds) && d.acquire(ctx) {
				results, err := analysis.MeasurePair(ctx, d.exe, [2]string{path, other.path}, t.bpm, t.loud)
				d.release()
				if err == nil {
					d.failures[mode].Store(0)
					other.reply <- &results[1]
					return results[0], nil
				}
				d.failures[mode].Add(1)
			}
			// Different lengths, unsupported FFmpeg or a bad input. Both
			// workers fall back independently, without sharing any results.
			other.reply <- nil
		case <-time.After(3 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	if !d.acquire(ctx) {
		return analysis.Result{}, ctx.Err()
	}
	defer d.release()
	return analysis.Measure(ctx, d.exe, path, t.bpm, t.loud)
}
