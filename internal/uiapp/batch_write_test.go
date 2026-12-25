package uiapp

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func openSuccessfulReport(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	eventually(t, tt, func() bool { return !a.writing.Peek() })
	tt.Advance(300 * time.Millisecond)
	if a.report.Peek() != nil || !tt.HasText("查看报告") {
		t.Fatal("expected a non-blocking completion with report action", a.report.Peek(), tt.Texts())
	}
	clickControl(t, tt, "查看报告")
	eventually(t, tt, func() bool { return a.report.Peek() != nil })
}

// Exercise the real job, its per-track undo receipts and ordered persisted
// report. The optional larger fixture keeps normal UI tests small.
func TestBatchWriteAndReceipts(t *testing.T) {
	n, size := 7, 16000
	if os.Getenv("MEIKOTAG_BATCH_MEASURE") == "1" {
		n, size = 12, 4<<20
	} else if os.Getenv("MEIKOTAG_BATCH_MEASURE") == "32" {
		n, size = 32, 4<<20
	}
	dir := t.TempDir()
	wave := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x00\x00\x00\x00"), make([]byte, size)...)
	binary.LittleEndian.PutUint32(wave[4:], uint32(len(wave)-8))
	binary.LittleEndian.PutUint32(wave[40:], uint32(size))
	paths := make([]string, n)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("track-%02d.wav", i))
		wave[44] = byte(i)
		if err := os.WriteFile(paths[i], wave, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, paths...)
	defer a.shutdown()
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == n && !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil
	})
	ids := a.ids.Peek().All()
	slices.Reverse(ids)
	work := job{batchPanel: batchPanel{targets: sliceSet(ids)}, values: media.Tags{"ALBUM": {"Test Album"}}, backup: true}
	preview, err := a.makePlan(t.Context(), planOptions{mode: "批量编辑", ids: ids, batch: &work})
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range preview.rows {
		if row.original.ID != ids[i] || !row.selected || row.proposal.Tags.First("ALBUM") != "Test Album" {
			t.Fatalf("preview %d: %+v", i, row)
		}
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	a.runJob(work)
	eventually(t, tt, func() bool { return !a.writing.Peek() })
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	openSuccessfulReport(t, a, tt)
	report := a.report.Peek()
	if report.Written != n || report.Total != n || report.Done != n || report.Issue != "" || report.Failed != 0 {
		t.Fatalf("save: %+v", report)
	}
	t.Logf("%d files, %d bytes each, backup on: %v, %.1f tracks/s, %d B, %d allocs", n, size, elapsed,
		float64(n)/elapsed.Seconds(), after.TotalAlloc-before.TotalAlloc, after.Mallocs-before.Mallocs)
	rows, err := a.db.ReportPage(t.Context(), report.Started, library.AnyState, 0)
	if err != nil || len(rows) != n {
		t.Fatalf("report: %v, %v", rows, err)
	}
	for i, row := range rows {
		if row.ID != ids[i] || row.State != library.Written {
			t.Fatalf("report order %d: %+v", i, row)
		}
		track, err := a.db.Track(row.ID)
		if err != nil || track.Album != "Test Album" {
			t.Fatal(track, err)
		}
		rec, ok := a.db.Receipt(row.Path)
		if !ok || rec.After != track.Stamp {
			t.Fatal("missing or stale receipt", row.Path, rec)
		}
		back, err := os.ReadFile(rec.Backup)
		if err != nil || len(back) != len(wave) || int(back[44]) >= len(paths) || paths[int(back[44])] != row.Path {
			t.Fatal("incorrect backup", row.Path, err)
		}
		if i == 0 {
			original, err := media.Restore(rec)
			if err != nil || original.Album == "Test Album" {
				t.Fatal("restore", err)
			}
		}
	}
}

func TestBatchPreviewBudget(t *testing.T) {
	budget := previewBudget{used: previewLimit - 10}
	art := []byte("1234567890")
	if !budget.reserve(nil, art) || !budget.reserve(nil, art) || budget.used != previewLimit {
		t.Fatal("charged shared artwork more than once")
	}
	if budget.reserve(nil, slices.Clone(art)) {
		t.Fatal("independent artwork bypassed the preview limit")
	}
}
