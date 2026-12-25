package library

import (
	"context"
	"errors"
	"fmt"
	"meikotag/internal/media"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRestrictionOrder(t *testing.T) {
	scope := IndexedIDs([]int64{7, 6, 2, 1, 1, 7, 1 << 40})
	for _, tc := range []struct {
		base Order
		want []int64
	}{
		{IDs([]int64{9, 6, 7, 4, 2, 1 << 40, 1}), []int64{6, 7, 2, 1 << 40, 1}},
		{IDRange(1, 12, true), []int64{7, 6, 2, 1}},
		{IDRange(2, 6, false), []int64{2, 6, 7}},
	} {
		got, e := tc.base.Restrict(t.Context(), scope)
		if e != nil || !slices.Equal(got.All(), tc.want) {
			t.Fatal(got.All(), e)
		}
		for i, v := range tc.want {
			if got.Index(v) != i {
				t.Fatal(i, v, got.Index(v))
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := IDRange(1, 20, false).Restrict(ctx, scope); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestReportSelectionAcrossPages(t *testing.T) {
	s := newStore(t)
	tracks := make([]media.Summary, 84)
	for i := range tracks {
		tracks[i].Path = fmt.Sprintf("album %d.flac", i)
	}
	if err := s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	rows := make([]Outcome, len(tracks))
	for i, v := range tracks {
		state := Skipped
		if i%2 == 1 {
			state = Failed
		}
		rows[i] = Outcome{ID: v.ID, State: state}
	}
	stats := BatchStats{Started: 102, Total: 84, Done: 84, Skipped: 42, Failed: 42}
	if err := s.SaveOutcomes(t.Context(), stats, rows); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(t.Context(), []int64{tracks[1].ID}); err != nil {
		t.Fatal(err)
	}
	ids, err := s.ReportSelection(t.Context(), 102, Failed)
	if err != nil || ids.Len() != 41 || ids.At(40) != tracks[83].ID || ids.Index(tracks[0].ID) != -1 || ids.Index(tracks[1].ID) != -1 {
		t.Fatal(ids, err)
	}
	if _, err = s.ReportSelection(t.Context(), 103, Skipped); err == nil {
		t.Fatal("stale report")
	}
}
func TestCachedFieldRecheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "song.flac")
	if err := os.WriteFile(path, []byte("temporary"), 0600); err != nil {
		t.Fatal(err)
	}
	stamp, err := media.FileStamp(path)
	if err != nil {
		t.Fatal(err)
	}
	row := media.Summary{Path: path, Stamp: stamp}
	r := NewFieldReader()
	r.entries[fieldKey{path: path, stamp: stamp}] = media.Tags{"LABEL": {"test"}}
	if _, fields, e := r.Checked(t.Context(), row); e != nil || fields.First("LABEL") != "test" {
		t.Fatal(e)
	}
	if err = os.WriteFile(path, []byte("changed externally"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, e := r.Checked(t.Context(), row); !errors.Is(e, media.ErrChanged) {
		t.Fatal("stale field used", e)
	}
}
