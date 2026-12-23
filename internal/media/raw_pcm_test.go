package media

import (
	"bytes"
	"os"
	"testing"
)

func TestRawPCMPlayback(t *testing.T) {
	for _, format := range RawSampleFormats() {
		t.Run(format, func(t *testing.T) {
			r, e := Read(fixture(t, format, make([]byte, 1920)))
			if e != nil || r.Format != RawPCM || r.Rate != 0 || r.Channels != 0 || r.Millis != 0 || !r.ExternalTags() || !MayHaveCompanion(r.Path) {
				t.Fatal(e, r.Summary)
			}
			if d, e := OpenRawPCM(r); e == nil || d != nil {
				t.Fatal("parameters required")
			}
			r.Tags = Tags{"PCM_CHANNELS": {"2"}, "PCM_RATE": {"8000"}}
			d, e := OpenRawPCM(r)
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
			if d.Len() != 1920/(int64(r.Bits)*2/8) || d.SampleRate() != 8000 || d.Channels() != 2 {
				t.Fatal(d.Len(), d.SampleRate(), d.Channels())
			}
			if e := d.SetPosition(d.Len() - 1); e != nil {
				t.Fatal(e)
			}
			if n, e := d.Read(make([]float32, 8)); e != nil || n != 2 {
				t.Fatal(n, e)
			}
		})
	}
}

func TestRawPCMCompanion(t *testing.T) {
	b := bytes.Repeat([]byte{192, 0, 0, 64, 0, 0}, 800)
	path := fixture(t, "raw", b)
	r, e := Read(path)
	if e != nil || ScanCandidate(path, false) || !ScanCandidate(path, true) {
		t.Fatal(e, r.Summary)
	}
	for _, p := range []Tags{{"PCM_RATE": {"abc"}}, {"PCM_CHANNELS": {"0"}}, {"PCM_FORMAT": {"U24BE"}, "PCM_CHANNELS": {"3"}}, {"PCM_FORMAT": {"F80LE"}}} {
		if _, _, e := Save(t.Context(), r, Patch{Tags: p}, true); e == nil {
			t.Fatal("bad stream parameters", p)
		}
	}
	if _, e = os.Lstat(TagPath(path)); !os.IsNotExist(e) {
		t.Fatal("invalid parameters saved", e)
	}
	p := Patch{Tags: Tags{"PCM_RATE": {"8000"}, "PCM_CHANNELS": {"2"}, "PCM_FORMAT": {"U24BE"}}}
	saved, _, e := Save(t.Context(), r, p, true)
	if e != nil || saved.Millis != 100 || saved.Rate != 8000 || saved.Channels != 2 || saved.Bits != 24 || !ScanCandidate(path, false) {
		t.Fatal(e, saved.Summary)
	}
	d, e := OpenRawPCM(saved)
	if e != nil {
		t.Fatal(e)
	}
	data := make([]float32, 2)
	n, e := d.Read(data)
	d.Close()
	if e != nil || n != 2 || data[0] != .5 || data[1] != -.5 {
		t.Fatal(e, n, data)
	}
	next, rec, e := Save(t.Context(), saved, Patch{Tags: Tags{"PCM_RATE": {"16000"}}}, true)
	if e != nil || next.Millis != 50 {
		t.Fatal(e, next.Summary)
	}
	back, e := Restore(rec)
	if e != nil || back.Revision != saved.Revision || back.Millis != 100 {
		t.Fatal(e, back.Summary)
	}
	after, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(after, b) {
		t.Fatal("source changed", e)
	}
}
