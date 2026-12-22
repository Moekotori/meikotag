package library

import (
	"os"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

func TestRenamePreservesIndexAndBackup(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	dir := t.TempDir()
	from, to := filepath.Join(dir, "before.wav"), filepath.Join(dir, "after.wav")
	if err := os.Mkdir(filepath.Dir(backupOf(from)), 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{from: "current", backupOf(from): "original"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := media.FileStamp(from)
	b, _ := media.FileStamp(backupOf(from))
	entries := []media.Summary{{Path: from, Stamp: a, Format: "WAV"}}
	if err := s.Put(entries); err != nil {
		t.Fatal(err)
	}
	x := entries[0]
	if _, err := s.PlanRename(ctx, x, to); err == nil {
		t.Fatal("orphaned an unregistered backup")
	}
	if err := s.RecordSave(x, media.Receipt{Path: from, Backup: backupOf(from), Before: b, After: a}); err != nil {
		t.Fatal(err)
	}
	p, err := s.PlanRename(ctx, x, to)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(to, []byte("do not replace"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Rename(ctx, p); err == nil {
		t.Fatal("overwrote intervening file")
	}
	if v, err := os.ReadFile(to); err != nil || string(v) != "do not replace" {
		t.Fatal(v, err)
	}
	if err = os.Remove(to); err != nil {
		t.Fatal(err)
	}
	if err = s.Rename(ctx, p); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{to: "current", backupOf(to): "original"} {
		if v, err := os.ReadFile(path); err != nil || string(v) != data {
			t.Fatal(v, err)
		}
	}
	found, err := s.Track(x.ID)
	if err != nil || found.Path != to {
		t.Fatal(found, err)
	}
	if rec, ok := s.Receipt(to); !ok || rec.Backup != backupOf(to) || rec.After != a || rec.Before != b {
		t.Fatal(rec)
	}
	if _, ok := s.Receipt(from); ok {
		t.Fatal("old history")
	}
	if r, err := s.Query(ctx, Query{Text: "after"}); err != nil || r.IDs.Len() != 1 {
		t.Fatal(r, err)
	}
	if _, err = s.PlanRename(ctx, found, filepath.Join(dir, "..", "new.wav")); err == nil {
		t.Fatal("path escape")
	}
	if _, err = s.db.Exec("INSERT INTO echo_links VALUES(?,?,?,?,?)", x.ID, "echo", "1", to, "batch"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.PlanRename(ctx, found, from); err == nil {
		t.Fatal("moved an ECHO track")
	}
}
