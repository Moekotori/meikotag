package echo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"meikotag/internal/analysis"
)

func TestAnalysisWorkerCount(t *testing.T) {
	for _, n := range []int{0, -1, 1, 3, MaxAnalysisWorkers, 999} {
		got := AnalysisOptions{Workers: n}.WorkerCount()
		if got < 1 || got > MaxAnalysisWorkers || n > 0 && got != min(n, MaxAnalysisWorkers) {
			t.Fatal(n, got)
		}
	}
}

func TestAnalysisProcessLimit(t *testing.T) {
	d := newTrackDecoder("", MaxAnalysisWorkers)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for range 16 {
		if !d.acquire(ctx) {
			t.Fatal("unexpected process limit")
		}
	}
	if cap(d.processes) != 16 {
		t.Fatal("unpaired files must not start more than 16 processes")
	}
	cancel()
	if d.acquire(ctx) {
		t.Fatal("started decoder after cancellation")
	}
	for range 16 {
		d.release()
	}
}

func TestAnalysisWorkers(t *testing.T) {
	for _, mode := range []string{"finish", "stop"} {
		t.Run(mode, func(t *testing.T) {
			src, db, first := analysisFixture(t, false)
			dir := filepath.Dir(first)
			for id := 8; id <= 15; id++ {
				path := filepath.Join(dir, strconv.Itoa(id)+".wav")
				if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
					t.Fatal(err)
				}
				fi, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms) VALUES(?,?,?,?)",
					id, path, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
					t.Fatal(err)
				}
			}
			const workers = 3
			a, err := newAnalyzer(src, Scope{Kind: "folder", Key: dir}, AnalysisOptions{BPM: true, Workers: workers})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			started, release := make(chan struct{}), make(chan struct{})
			var active, calls atomic.Int32
			a.measure = func(ctx context.Context, path string, _ target) (analysis.Result, error) {
				if active.Add(1) > workers {
					t.Error("exceeded worker limit")
				}
				defer active.Add(-1)
				if calls.Add(1) == workers {
					close(started)
				}
				// Hold the first song until another song is visible in SQLite.
				// On Stop, leave only one song able to complete.
				wait := started
				if path == first || mode == "stop" && filepath.Base(path) != "8.wav" {
					wait = release
				}
				select {
				case <-ctx.Done():
					return analysis.Result{}, ctx.Err()
				case <-wait:
				}
				if filepath.Base(path) == "10.wav" {
					return analysis.Result{}, errors.New("bad input")
				}
				return analysis.Result{BPM: 123, Confidence: .9}, nil
			}
			progressed := false
			p, err := a.run(ctx, nil, func(p Progress) {
				if progressed || p.BPM == 0 {
					return
				}
				progressed = true
				var written int
				if err := db.QueryRow("SELECT count(*) FROM tracks WHERE id!=7 AND bpm=123").Scan(&written); err != nil || written == 0 {
					t.Error("no early commit", err, written)
				}
				if mode == "stop" {
					cancel()
				} else {
					close(release)
				}
			})
			if !progressed || active.Load() != 0 {
				t.Fatal("missing progress or leaked workers", active.Load(), p, err)
			}
			if mode == "stop" {
				if !errors.Is(err, context.Canceled) || p != (Progress{Seen: 1, BPM: 1}) {
					t.Fatal(p, err)
				}
			} else if err != nil || calls.Load() != 9 || p != (Progress{Seen: 9, BPM: 8, Failed: 1, LastError: "10.wav · bad input"}) {
				t.Fatal(calls.Load(), p, err)
			}
			var saved int
			if err := db.QueryRow("SELECT count(*) FROM tracks WHERE bpm=123").Scan(&saved); err != nil || saved != p.BPM {
				t.Fatal(saved, p, err)
			}
		})
	}
}

func TestAnalysisSelectionErrorCancelsWorkers(t *testing.T) {
	src, db, file := analysisFixture(t, false)
	a, err := newAnalyzer(src, Scope{}, AnalysisOptions{BPM: true, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	started := make(chan struct{})
	a.measure = func(ctx context.Context, _ string, _ target) (analysis.Result, error) {
		close(started)
		<-ctx.Done()
		return analysis.Result{}, ctx.Err()
	}
	broken := errors.New("selection interrupted")
	selection := func(yield func(Ref, error) bool) {
		if yield(Ref{Source: src.Path, ID: "7", RawPath: file}, nil) {
			select {
			case <-started:
				yield(Ref{}, broken)
			case <-ctx.Done():
			}
		}
	}
	p, err := a.run(ctx, selection, nil)
	if !errors.Is(err, broken) || p != (Progress{}) || ctx.Err() != nil {
		t.Fatal(p, err, ctx.Err())
	}
	var n int
	if err := db.QueryRow("SELECT count(bpm) FROM tracks").Scan(&n); err != nil || n != 0 {
		t.Fatal(err, n)
	}
}

func TestAnalysisBadNeighbor(t *testing.T) {
	src, db, first := analysisFixture(t, true)
	bad := filepath.Join(filepath.Dir(first), "broken.wav")
	if err := os.WriteFile(bad, []byte("not audio"), 0600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE tracks SET duration=12 WHERE id=7"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms,duration) VALUES(8,?,?,?,12)",
		bad, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	opts := AnalysisOptions{BPM: true, Loudness: true, Workers: 2}
	p, err := Analyze(t.Context(), src, Scope{}, opts, nil, nil)
	if err != nil || p.Seen != 2 || p.BPM != 1 || p.Loudness != 1 || p.Failed != 1 {
		t.Fatal(p, err)
	}
	var isolated bool
	err = db.QueryRow(`SELECT (SELECT bpm=120 FROM tracks WHERE id=7)
		AND (SELECT bpm IS NULL FROM tracks WHERE id=8)
		AND (SELECT count(*)=1 AND min(track_id)=7 FROM local_track_loudness)
		AND (SELECT count(*)=1 AND min(track_id)=7 FROM local_track_loudness_cache)`).Scan(&isolated)
	if err != nil || !isolated {
		t.Fatal("bad neighbor affected writeback", err)
	}
}
