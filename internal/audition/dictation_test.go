package audition

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meikotag/internal/media"
	"meikotag/internal/preview"
)

// The optional binary is built independently of normal Go builds.
func TestDictationInterop(t *testing.T) {
	path := os.Getenv("MEIKOTAG_DSS_SAMPLE")
	if path == "" {
		t.Skip("requires meiko-dss and the Grundig fixture")
	}
	for _, mode := range []byte{0, 6, 7, 255} {
		file := path
		rate, frames := 16000, int64(57984)
		if mode != 255 {
			data := make([]byte, 2048)
			copy(data, "\x03ds2")
			copy(data[1536:], []byte{15, 3, 6, 255, mode, 255})
			for i := 1542; i < len(data); i++ {
				data[i] = byte(i % 113)
			}
			file = filepath.Join(t.TempDir(), "录音.ds2")
			if e := os.WriteFile(file, data, 0600); e != nil {
				t.Fatal(e)
			}
			frames = 6 * 256
			if mode == 0 {
				rate, frames = 12000, 6*288
			}
		}
		r, e := media.Read(file)
		if e != nil || r.Rate != rate || r.ExternalTags() != (mode == 255) {
			t.Fatal(mode, e, r.Summary)
		}
		d, e := preview.OpenDictation(t.Context(), file)
		if e != nil {
			t.Fatal(mode, e)
		}
		defer d.Close()
		if d.Len() != frames || d.SampleRate() != rate || d.Channels() != 1 {
			t.Fatal(mode, d.Len(), d.SampleRate())
		}
		got := make([]float32, frames)
		for at := 0; at < len(got); {
			n, e := d.Read(got[at:])
			if e != nil || n == 0 {
				t.Fatal(mode, at, e)
			}
			at += n
		}
		if n, e := d.Read(got); n != 0 || e != io.EOF {
			t.Fatal(mode, n, e)
		}
		if mode == 255 && !slices.ContainsFunc(got, func(v float32) bool { return v != 0 }) {
			t.Fatal("silent fixture")
		}
		if e = d.SetPosition(123); e != nil {
			t.Fatal(e)
		}
		var buf [512]float32
		if n, e := d.Read(buf[:]); e != nil || n != len(buf) || !slices.Equal(buf[:], got[123:123+n]) {
			t.Fatal(mode, n, e)
		}
		d.Close()
		if mode != 255 {
			next, rec, e := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"COMMENT": {"录音"}}}, true)
			if e != nil || next.ExternalTags() {
				t.Fatal(mode, e)
			}
			again, e := preview.OpenDictation(t.Context(), file)
			if e != nil {
				t.Fatal(e)
			}
			n, e := again.Read(buf[:])
			again.Close()
			if e != nil || n != len(buf) || !slices.Equal(buf[:], got[:n]) {
				t.Fatal(mode, n, e)
			}
			if _, e = media.Restore(rec); e != nil {
				t.Fatal(e)
			}
		}
	}
}
