package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNewPlaylistOrdered(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	dir := t.TempDir()
	a := renameTrack(t, s, dir, "#第一首.wav", "none")
	b := renameTrack(t, s, filepath.Join(dir, "音乐"), "片段 2.wav", "none")
	ids := []int64{b.Track.ID, a.Track.ID}
	dest := filepath.Join(dir, "我听.m3u8")
	if err := s.ExportPlaylist(ctx, dest, slices.Values(ids), 2); err != nil {
		t.Fatal(err)
	}
	want := "#EXTM3U\n音乐/片段 2.wav\n./#第一首.wav\n"
	assertRenameFile(t, dest, want)
	slices.Reverse(ids)
	if err := s.ExportPlaylist(ctx, dest, slices.Values(ids), 2); err == nil {
		t.Fatal("overwrote playlist")
	}
	assertRenameFile(t, dest, want)
	dest = filepath.Join(dir, "other.m3u8")
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.ExportPlaylist(cancelCtx, dest, slices.Values(ids), 2); err == nil {
		t.Fatal("canceled")
	}
	if err := s.ExportPlaylist(ctx, dest, slices.Values(ids), 3); err == nil {
		t.Fatal("wrong count")
	}
	putRenameFile(t, b.Track.Path, "edited")
	if err := s.ExportPlaylist(ctx, dest, slices.Values(ids), 2); err == nil {
		t.Fatal("stale file")
	}
	if _, e := os.Stat(dest); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	assertNoPlaylistTemps(t, dir)
}
