package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// All sources, backup files and restore targets are disposable test fixtures.
func TestReviewGalleryConflict(t *testing.T) {
	for _, kind := range []string{"flac", "mp3"} {
		t.Run(kind, func(t *testing.T) {
			data := flacFixture()
			if kind == "mp3" {
				data = mp3Fixture(80 << 10)
			}
			path := fixture(t, kind, data)
			r, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			ps := PictureList{{Kind: 3, Description: "front", Data: cover(t)}, {Kind: 4, Description: "back-A", Data: cover(t)}}
			r, _, err = Save(t.Context(), r, ps.Patch(), true)
			if err != nil {
				t.Fatal(err)
			}
			old, err := ReadPictures(t.Context(), r)
			if err != nil {
				t.Fatal(err)
			}
			// The user edits the front while another tagger edits only the back and preserves mtime.
			old[0].Description = "cover"
			ps[1].Description = "back-B"
			_, _, err = Save(t.Context(), r, ps.Patch(), false)
			if err != nil {
				t.Fatal(err)
			}
			st := time.Unix(0, r.Modified)
			if err = os.Chtimes(path, st, st); err != nil {
				t.Fatal(err)
			}
			current, err := Read(path)
			if err != nil || current.Stamp != r.Stamp {
				t.Fatalf("unexpected fixture change: %v %v %v", err, current.Stamp, r.Stamp)
			}
			before, err := ReadPictures(t.Context(), current)
			if err != nil || before[1].Description != "back-B" {
				t.Fatal("fixture not externally modified", err)
			}
			t.Logf("identical stamp=%v, identical revision=%v, identical change token=%v", r.Stamp == current.Stamp, r.Revision == current.Revision, r.CacheToken() == current.CacheToken())
			after, _, err := Save(t.Context(), r, old.Patch(), true)
			if errors.Is(err, ErrChanged) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := ReadPictures(t.Context(), after)
			if err != nil {
				t.Fatal(err)
			}
			if got[1].Description != "back-B" {
				t.Errorf("conflicting gallery save accepted, external back-B overwritten with %s", got[1].Description)
			}
		})
	}
}

func TestReviewFirstSidecarCancel(t *testing.T) {
	path := fixture(t, "raw", bytes.Repeat([]byte{192, 0, 0, 64, 0, 0}, 800))
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"first"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, receipt, err := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"second"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	oldBackup, err := os.ReadFile(receipt.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(TagPath(path), TagPath(path)+".moved"); err != nil {
		t.Fatal(err)
	}
	original, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Deliver cancel at the regular post-marker check. A deterministic context
	// checks for the new marker synchronously; no sleeps, threads or disk tricks.
	markerCtx := &reviewCancelAfterMarker{Context: ctx, backup: receipt.Backup, stop: cancel}
	_, _, err = Save(markerCtx, original, Patch{Tags: Tags{"TITLE": {"third"}}}, true)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected a canceled save: %v", err)
	}
	if _, err = os.Stat(TagPath(path)); !os.IsNotExist(err) {
		t.Fatal("new sidecar published")
	}
	got, err := os.ReadFile(receipt.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(oldBackup, got) {
		t.Errorf("canceled save replaced prior %d-byte backup with %q (%d bytes)", len(oldBackup), got[:8], len(got))
	}
}

type reviewCancelAfterMarker struct {
	context.Context
	backup string
	stop   context.CancelFunc
}

func (c *reviewCancelAfterMarker) Err() error {
	if b, e := os.ReadFile(c.backup); e == nil && bytes.HasPrefix(b, []byte(sideEmpty)) {
		c.stop()
	}
	return c.Context.Err()
}

func TestReviewGuardedTemp(t *testing.T) {
	path := fixture(t, "wav", waveFixture("RIFF"))
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := SaveGuarded(t.Context(), r, Patch{Tags: Tags{"TITLE": {"edit"}}}, true, func() error {
		// Simulate a temporary-file change during the external guard's wait.
		paths, e := filepath.Glob(filepath.Join(filepath.Dir(path), ".echo-tags-meikotag-*.wav"))
		if e != nil || len(paths) != 1 {
			t.Fatalf("temporary list: %v %v", paths, e)
		}
		return os.Truncate(paths[0], 0)
	})
	if err != nil {
		got, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(got, waveFixture("RIFF")) {
			t.Fatal("guard failure did not retain original", e)
		}
		return
	}
	st, err := FileStamp(path)
	if err != nil {
		t.Fatal(err)
	}
	if st != after.Stamp {
		t.Errorf("save returned success, expected %d bytes but actual file has %d bytes", after.Size, st.Size)
	}
}

func TestStagedPathReplacedWithSameStamp(t *testing.T) {
	initial := waveFixture("RIFF")
	path := fixture(t, "wav", initial)
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r, rec, err := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"first"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	replaced := false
	_, _, err = SaveGuarded(t.Context(), r, Patch{Tags: Tags{"TITLE": {"second"}}}, true, func() error {
		p, e := filepath.Glob(filepath.Join(filepath.Dir(path), ".echo-tags-meikotag-*.wav"))
		if e != nil || len(p) != 1 {
			t.Fatalf("staged file: %v %v", p, e)
		}
		info, e := os.Stat(p[0])
		if e != nil {
			return e
		}
		if e = os.Rename(p[0], p[0]+".saved"); e != nil {
			return e
		}
		if e = os.WriteFile(p[0], make([]byte, info.Size()), 0600); e != nil {
			return e
		}
		if e = os.Chtimes(p[0], info.ModTime(), info.ModTime()); e != nil {
			return e
		}
		replaced = true
		return nil
	})
	if !replaced || !errors.Is(err, ErrChanged) {
		t.Fatalf("replaced=%v error=%v", replaced, err)
	}
	if current, e := Read(path); e != nil || current.Title != "first" {
		t.Fatal("original changed", e)
	}
	if b, e := os.ReadFile(rec.Backup); e != nil || !bytes.Equal(b, initial) {
		t.Fatal("undo lost", e)
	}
}
