package library

import (
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func TestRawPCMExplicitSelection(t *testing.T) {
	ctx, dir, s := t.Context(), t.TempDir(), newStore(t)
	p := filepath.Join(dir, "recording.pcm")
	putRenameFile(t, p, strings.Repeat("\x00\x40", 800))
	putRenameFile(t, filepath.Join(dir, "image.raw"), strings.Repeat("camera", 20))
	if progress, e := s.Scan(ctx, []string{dir}, nil); e != nil || progress.Seen != 0 {
		t.Fatal(e, progress)
	}
	_, r, e := s.OpenForEdit(ctx, []string{p}, nil)
	if e != nil || r == nil || r.Format != media.RawPCM {
		t.Fatal(e, r)
	}
	patch := media.Patch{Tags: media.Tags{"PCM_RATE": {"8000"}, "PCM_CHANNELS": {"1"}, "PCM_FORMAT": {"S16LE"}, "TITLE": {"Wind"}}}
	if _, _, e := media.Save(ctx, *r, patch, true); e != nil {
		t.Fatal(e)
	}
	if progress, e := s.Scan(ctx, []string{dir}, nil); e != nil || progress.Seen != 1 || progress.Failed != 0 {
		t.Fatal(e, progress)
	}
	if track, e := media.Probe(p); e != nil || track.Title != "Wind" || track.Millis != 100 {
		t.Fatal(e, track)
	}
}
