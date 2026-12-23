package media

import (
	"bytes"
	"os"
	"testing"
)

func TestLASeekOffsets(t *testing.T) {
	// Model two seek points, the final boundary, and an unrelated WAVE
	// chunk. Neither a growing tag nor a shrinking tag may move the offsets
	// relative to the compressed payload.
	const samples = 2*61440*19 + 1024
	b := make([]byte, 256)
	copy(b, "LA04")
	le.PutUint32(b[4:], 48+samples*2)
	copy(b[8:], "WAVE")
	le.PutUint32(b[12:], 36)
	copy(b[16:], "fmt ")
	le.PutUint32(b[20:], 16)
	b[24], b[26], b[36], b[38] = 1, 2, 4, 16
	le.PutUint32(b[28:], 44100)
	le.PutUint32(b[32:], 176400)
	copy(b[40:], "JUNK\x03\x00\x00\x00abc\x00")
	le.PutUint32(b[52:], samples)
	b[56] = 1
	for i, n := range []uint32{100, 160, 256} {
		le.PutUint32(b[61+i*4:], n)
	}
	for i := 73; i < len(b); i++ {
		b[i] = byte(i)
	}
	path := fixture(t, "la", b)
	r, e := Read(path)
	if e != nil || r.ExternalTags() {
		t.Fatal("initial read", e)
	}
	for _, title := range []string{"冬日的音乐 · track 01", "短", ""} {
		p := Patch{Tags: Tags{"TITLE": {title}}}
		if title == "" {
			p.Tags["TITLE"] = nil
		}
		r, _, e = Save(t.Context(), r, p, true)
		if e != nil || r.ExternalTags() || r.Tags.First("TITLE") != title {
			t.Fatal(title, e)
		}
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		delta := len(raw) - len(b)
		if int(le.Uint32(raw[12:])) != 36+delta || int(le.Uint32(raw[4:])) != 48+samples*2+delta || !bytes.Equal(raw[40:52], b[40:52]) || !bytes.Equal(raw[73+delta:], b[73:]) {
			t.Fatal("header, unknown chunk or payload changed", delta)
		}
		for i, n := range []int{100, 160, 256} {
			if int(le.Uint32(raw[61+delta+i*4:])) != n+delta {
				t.Fatal("seek", delta, i)
			}
		}
	}
	// Unknown index layouts still allow companion edits, leaving the bytes
	// untouched instead of guessing the location of the audio.
	le.PutUint32(b[65:], 90)
	path = fixture(t, "la", b)
	r, e = Read(path)
	if e != nil || !r.ExternalTags() {
		t.Fatal("accepted non-monotone offsets", e)
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Side"}}}, true)
	if e != nil || !r.HasCompanion() {
		t.Fatal("missing companion", e)
	}
	if raw, e := os.ReadFile(path); e != nil || !bytes.Equal(raw, b) {
		t.Fatal("unexpected audio write", e)
	}
}
