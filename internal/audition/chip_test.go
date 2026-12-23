package audition

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meikotag/internal/media"
	"meikotag/internal/preview"
)

// Point this at the local ZXTune samples, never download media in tests.
func TestChipInterop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_CHIP_SAMPLES")
	if dir == "" {
		t.Skip("requires zxtune123 and local samples")
	}
	for _, base := range []string{"s.dsf", "Love_Is_a_Shield.sid", "knifus.nsf", "stripped.gbs", "ala-16.spc", "intro.sap", "AYMD39.ay", "MSX_Fan.kss", "raiden.hes", "TheLionKing.gym", "EarthwormJim.vgm"} {
		t.Run(base, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r, e := media.Read(filepath.Join(dir, base))
			if e != nil {
				t.Fatal(e)
			}
			var tmp string
			d, e := preview.OpenChip(ctx, r.Millis, func(c context.Context, path string) (string, error) { tmp = path; return r.StageChip(c, path) })
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
			frames := int64(0)
			var match []float32
			for range 100 {
				var out [4096]float32
				n, e := d.Read(out[:])
				if e != nil && e != io.EOF {
					t.Fatal(e)
				}
				if n == 0 {
					break
				}
				if slices.ContainsFunc(out[:n], func(v float32) bool { return v != 0 }) {
					match = slices.Clone(out[:n])
					break
				}
				frames += int64(n / 2)
			}
			if len(match) == 0 {
				t.Fatal("no audible samples")
			}
			if e = d.SetPosition(frames); e != nil {
				t.Fatal(e)
			}
			out := make([]float32, len(match))
			if n, e := d.Read(out); n != len(match) || e != nil || !slices.Equal(out, match) {
				t.Fatalf("seek %v %d", e, n)
			}
			if base == "s.dsf" {
				if e := d.SetPosition(44099); e != nil {
					t.Fatal(e)
				}
				if n, e := d.Read(out); n != 2 || e != nil || d.Len() != 44100 {
					t.Fatalf("last %d %d %v", n, d.Len(), e)
				}
				if n, e := d.Read(out); n != 0 || e != io.EOF {
					t.Fatalf("trailer %d %v", n, e)
				}
			}
			cancel()
			if _, e = d.Read(out); !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
			if e = d.Close(); e != nil {
				t.Fatal(e)
			}
			if _, e = os.Stat(tmp); !os.IsNotExist(e) {
				t.Fatal("temporary files retained", e)
			}
		})
	}
}

func TestTrackerInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_CHIP_SAMPLES") == "" {
		t.Skip("requires ZXTune and FFmpeg")
	}
	// One ProTracker pattern, one looping 64-byte synthetic square wave.
	data := make([]byte, 1084+1024+64)
	copy(data, "Example")
	data[43], data[45], data[49], data[950] = 32, 64, 32, 1
	copy(data[1080:], "M.K.")
	copy(data[1084:], []byte{1, 172, 16, 0})
	for i := range 64 {
		data[1084+1024+i] = byte(96 + (i/32)*64)
	}
	path := filepath.Join(t.TempDir(), "测试.mod")
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := media.Read(path)
	if e != nil {
		t.Fatal(e)
	}
	read := func(r media.Record) []float32 {
		t.Helper()
		d, e := preview.OpenChip(t.Context(), r.Millis, r.StageChip)
		if e != nil {
			t.Fatal(e)
		}
		defer d.Close()
		out := make([]float32, 2048)
		n, e := d.Read(out)
		if e != nil || n == 0 || !slices.ContainsFunc(out[:n], func(v float32) bool { return v != 0 }) {
			t.Fatal(n, e)
		}
		return out[:n]
	}
	before := read(r)
	next, rec, e := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Song"}}}, true)
	if e != nil || next.HasCompanion() {
		t.Fatal(e)
	}
	if after := read(next); !slices.Equal(before, after) {
		t.Fatal("sound changed")
	}
	d, e := preview.Open(t.Context(), path, 0)
	if e != nil {
		t.Fatal(e)
	}
	e = d.Prime()
	// Match the UI's reset before restoring. FFmpeg keeps a shared
	// reader open until Close, so Windows may reject replacement.
	d.Close()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = media.Restore(rec); e != nil {
		t.Fatal(e)
	}
}
