package library

import (
	"meikotag/internal/media"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionPlaylistCopy(t *testing.T) {
	dir := t.TempDir()
	song := func(name string) media.Summary {
		f := filepath.Join(t.TempDir(), name)
		if e := os.WriteFile(f, []byte("sample"), 0600); e != nil {
			t.Fatal(e)
		}
		stamp, e := media.FileStamp(f)
		if e != nil {
			t.Fatal(e)
		}
		return media.Summary{Path: f, Stamp: stamp}
	}
	old, dst := song("old.mp3"), song("新 & 2.flac")
	path := filepath.Join(dir, "collection.m3u8")
	original := "#EXTM3U\r\n" + old.Path + "\r\nother.mp3\r\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	plan, e := PlanPlaylistCopy(t.Context(), path, []UpgradePair{{old, dst}})
	if e != nil || plan.Entries != 1 {
		t.Fatal(plan, e)
	}
	if e = plan.Export(t.Context()); e != nil {
		t.Fatal(e)
	}
	out, _ := os.ReadFile(plan.Output)
	if string(out) != strings.Replace(original, old.Path, dst.Path, 1) {
		t.Fatal(string(out))
	}
	if e = plan.Export(t.Context()); e == nil {
		t.Fatal("overwrote existing copy")
	}
	in, _ := os.ReadFile(path)
	if string(in) != original {
		t.Fatal("changed original")
	}
	if err := os.Remove(plan.Output); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst.Path, []byte("changed file"), 0600); err != nil {
		t.Fatal(err)
	}
	if e = plan.Export(t.Context()); e == nil {
		t.Fatal("accepted stale track")
	}
	if _, e = os.Stat(plan.Output); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
