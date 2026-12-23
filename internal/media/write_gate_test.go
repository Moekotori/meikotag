package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
)

func TestWriteGateAliasesAndCapacity(t *testing.T) {
	dir := t.TempDir()
	paths := make([]string, MaxFileWrites+1)
	for i := range paths {
		paths[i] = filepath.Join(dir, string(rune('a'+i))+".flac")
		if err := os.WriteFile(paths[i], flacFixture(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(dir, "alias.flac")
	if err := os.Link(paths[0], alias); err != nil {
		t.Skip("hard links unavailable", err)
	}
	if err := checkBackupFolder(filepath.Join(dir, BackupFolder)); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(paths[1], backupPath(paths[0])); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		var g writeGate
		blocked := func(path string) {
			t.Helper()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				w, err := g.acquire(ctx, path, false)
				if err == nil {
					g.release(w)
				}
				done <- err
			}()
			synctest.Wait()
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("admitted conflicting path %s: %v", path, err)
			}
		}
		w, err := g.acquire(t.Context(), paths[0], true)
		if err != nil {
			t.Fatal(err)
		}
		blocked(paths[0])
		blocked(alias)
		blocked(paths[1]) // hard link to the active backup
		g.release(w)

		var held []*writeClaim
		for _, path := range paths[:MaxFileWrites] {
			w, err := g.acquire(t.Context(), path, false)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, w)
		}
		blocked(paths[MaxFileWrites])
		for _, w := range held {
			g.release(w)
		}
	})
}

func TestSaveAndRestoreShareClaim(t *testing.T) {
	path := fixture(t, "flac", flacFixture())
	first, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	patch := Patch{Tags: Tags{"TITLE": {"different length for the saved title"}}}
	saved, rec, err := Save(t.Context(), first, patch, true)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		held, err := writes.acquire(t.Context(), path, true)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		restoreDone := make(chan error, 1)
		saveDone := make(chan error, 1)
		go func() {
			_, err := Restore(rec)
			restoreDone <- err
		}()
		go func() {
			_, _, err := Save(ctx, saved, Patch{Tags: Tags{"TITLE": {"Canceled"}}}, true)
			saveDone <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-saveDone; !errors.Is(err, context.Canceled) {
			t.Error("waiting save", err)
		}
		if len(restoreDone) != 0 {
			t.Error("restore bypassed the active writer")
		}
		writes.release(held)
		if err := <-restoreDone; err != nil {
			t.Fatal(err)
		}
	})
	if _, _, err := Save(t.Context(), saved, patch, true); !errors.Is(err, ErrChanged) {
		t.Fatal("stale save overwrote the restored track", err)
	}
	if r, err := Read(path); err != nil || r.Stamp != first.Stamp || r.Title != first.Title {
		t.Fatal("original was not restored", err)
	}
}
