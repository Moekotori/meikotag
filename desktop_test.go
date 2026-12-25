package main

import (
	"path/filepath"
	"testing"
)

func TestDesktopLauncher(t *testing.T) {
	for _, args := range [][]string{nil, {"--desktop"}, {"--desktop", "-library", "some.db"}, {"--", "--desktop"}, {"-echo-stdin"}} {
		if desktopCommand(args) {
			t.Fatalf("unexpected desktop forwarding: %v", args)
		}
	}
	if !desktopCommand([]string{"--desktop", "--", "-library", "春 #2.wav"}) {
		t.Fatal("launcher syntax")
	}
	dir := t.TempDir()
	want := filepath.Join(dir, "-library")
	if desktopPath("-library", dir) != want || desktopPath(want, "") != want || desktopPath("file", "") != "" || desktopPath("", dir) != "" {
		t.Fatal("invalid path resolution")
	}
}
