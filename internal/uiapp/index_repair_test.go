package uiapp

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/media"
)

func TestCommittedBatchRepairsOnlyIndex(t *testing.T) {
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "repair.sqlite")
	db := reviewOpen(t, dbPath)
	file := tempWave(t)
	r := reviewIndex(t, db, file)
	reviewDraft(t, db, r, "confirmed")
	other, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = other.Exec("CREATE TRIGGER simulate_index_failure BEFORE UPDATE ON tracks BEGIN SELECT RAISE(FAIL,'test index failure');END;"); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, db: db}
	j := job{batchPanel: batchPanel{targets: sliceSet([]int64{r.ID}), drafts: true}, backup: true}
	result := a.execute(ctx, j, func(string) {}, func(int64) {})
	if result.Written != 1 || result.Failed != 0 || result.ToRepair != 1 || result.Issue != "" {
		t.Fatal(result)
	}
	after, err := media.Read(file)
	if err != nil || after.Title != "confirmed" {
		t.Fatal(err, after.Title)
	}
	fi, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.Exec("DROP TRIGGER simulate_index_failure"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = reviewOpen(t, dbPath)
	stats, e := db.LastBatch(ctx)
	if e != nil || stats != result.BatchStats {
		t.Fatal(e, stats)
	}
	if rows, e := db.WorkPage(ctx, stats.Started, 0, library.Failed, ""); e != nil || len(rows) != 0 {
		t.Fatal("committed file can be retried", rows, e)
	}
	// A different editor may have already started a later draft.
	after.ID = r.ID
	reviewDraft(t, db, after, "keep this draft")
	n, e := db.RepairIndexes(ctx, nil)
	if e != nil || n != 1 {
		t.Fatal(n, e)
	}
	if saved, e := db.Track(r.ID); e != nil || saved.Title != "confirmed" {
		t.Fatal(saved, e)
	}
	if draft, e := db.ReadDraft(ctx, r.ID); e != nil || draft.Patch.Tags.First("TITLE") != "keep this draft" {
		t.Fatal("lost newer draft", e)
	}
	if rec, ok := db.Receipt(file); !ok || rec.Backup == "" || rec.After != after.Stamp {
		t.Fatal("backup receipt missing", rec)
	}
	if current, e := os.Stat(file); e != nil || !os.SameFile(fi, current) || !fi.ModTime().Equal(current.ModTime()) {
		t.Fatal("repair rewrote audio", e)
	}
	if next, e := db.LastBatch(ctx); e != nil || next.ToRepair != 0 || next.Written != 1 {
		t.Fatal("stale report", e, next)
	}
	if n, e = db.RepairIndexes(ctx, nil); e != nil || n != 0 {
		t.Fatal("repeated repair", e, n)
	}
}

func TestFailedRepairReceiptNeverRetriesAudio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noreceipt.sqlite")
	db := reviewOpen(t, path)
	r := reviewIndex(t, db, tempWave(t))
	other, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err = other.Exec(`CREATE TRIGGER fail_index BEFORE UPDATE ON tracks BEGIN SELECT RAISE(FAIL,'index'); END;
	CREATE TRIGGER fail_ticket BEFORE INSERT ON index_repairs BEGIN SELECT RAISE(FAIL,'ticket'); END;`); err != nil {
		t.Fatal(err)
	}
	a := App{ctx: t.Context(), db: db}
	j := job{batchPanel: batchPanel{targets: sliceSet([]int64{r.ID})}, values: media.Tags{"TITLE": {"committed"}}, backup: true}
	report := a.execute(t.Context(), j, func(string) {}, func(int64) {})
	if report.Written != 1 || report.Failed != 0 || report.ToRepair != 0 || report.Issue == "" {
		t.Fatal(report)
	}
	if disk, err := media.Read(r.Path); err != nil || disk.Title != "committed" {
		t.Fatal(disk.Title, err)
	}
	if n, err := db.PendingRepairs(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
