package uiapp

import (
	"slices"
	"strings"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

// Recreate an old index without relying on an opportunistic NTFS rename:
// creation time from the staging name, change token from the published file.
func TestForceRematchRepairsOnlyVerifiedKeys(t *testing.T) {
	ctx := t.Context()
	path, j := sampleJob(t, 4)
	if r := runIsolated(t, path, j, &simulatedCatalog{Client: match.NewClient()}, false); r.Written != 4 || r.ToRepair != 0 {
		t.Fatal(r)
	}
	db := reviewOpen(t, path)
	var stored []media.Summary
	var first media.Record
	for id := int64(1); id <= 4; id++ {
		row, err := db.Track(id)
		if err != nil {
			t.Fatal(err)
		}
		r, err := media.Read(row.Path)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.FileKey) != 20 || len(r.CacheToken()) != 20 {
			t.Skip("volume does not provide Windows file IDs and change times")
		}
		r.ID = id
		key := []byte(r.FileKey)
		key[12] ^= 1
		switch id {
		case 1:
			first = r
		case 2: // Same metadata alone does not prove file identity.
			r = media.Record{Summary: r.Summary, Revision: r.Revision}
		case 3:
			r.Revision = "different metadata"
		case 4:
			key[8] ^= 1 // Different file index, even with a matching completion.
		}
		if err = db.MarkFilled(ctx, r, j.profile()); err != nil {
			t.Fatal(err)
		}
		row.FileKey = string(key)
		stored = append(stored, row)
	}
	if err := db.Put(stored); err != nil {
		t.Fatal(err)
	}
	j.force = true
	c := &simulatedCatalog{Client: match.NewClient()}
	a := &App{ctx: ctx, db: db, online: c}
	report := a.execute(ctx, j, func(string) {}, func(int64) {})
	rows, err := db.ReportPage(ctx, report.Started, library.AnyState, 0)
	if err != nil || report.Issue != "" || report.Skipped != 4 || len(rows) != 4 || !slices.Equal(c.seen, []string{"Song0"}) {
		t.Fatalf("seen=%v report=%+v rows=%+v err=%v", c.seen, report, rows, err)
	}
	for _, item := range rows {
		got, err := db.Track(item.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := stored[item.ID-1].FileKey
		if item.ID == first.ID {
			want = first.FileKey
			if !strings.HasPrefix(item.Note, "无可写差异") {
				t.Fatal(item)
			}
		} else if !strings.Contains(item.Note, "已更换") {
			t.Fatal(item)
		}
		if got.FileKey != want {
			t.Fatalf("id=%d key=%x want=%x", item.ID, got.FileKey, want)
		}
	}
	// The verified key must also be reflected in the queue, or the guard
	// immediately before a real write would reject this same track.
	if err := db.CheckWork(ctx, library.WorkItem{Started: report.Started, Seq: 1, ID: first.ID}); err != nil {
		t.Fatal(err)
	}
}
