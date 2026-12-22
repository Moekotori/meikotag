package media

import (
	"bytes"
	"math"
	"os"
	"testing"
)

func cafFixture() []byte {
	b := []byte("caff\x00\x01\x00\x00")
	chunk := func(tag string, body []byte) {
		b = append(b, tag...)
		b = be.AppendUint64(b, uint64(len(body)))
		b = append(b, body...)
	}
	desc := be.AppendUint64(nil, math.Float64bits(8000))
	desc = append(desc, "lpcm"...)
	for _, v := range []uint32{2, 2, 1, 1, 16} {
		desc = be.AppendUint32(desc, v)
	}
	chunk("desc", desc)
	chunk("free", other)
	chunk("data", append(make([]byte, 4), sound...))
	return b
}

func TestCAFTextAndPreservation(t *testing.T) {
	b := cafFixture()
	path := fixture(t, "CAF", b)
	r, e := Read(path)
	if e != nil || r.Rate != 8000 || r.Millis != 512 || r.Channels != 1 || r.Bits != 16 || r.SupportsSYLT() {
		t.Fatal(e, r.Summary)
	}
	p := Patch{Tags: Tags{"TITLE": {"风"}, "ARTIST": {"Moe"}, "TRACKNUMBER": {"5"}, "LYRICS": {"[00:00.01]雨"}, "LYRICS:TRANSLATION": {"Rain"}}}
	r, _, e = Save(t.Context(), r, p, false)
	if e != nil {
		t.Fatal(e)
	}
	s, e := Probe(path)
	if e != nil || s.Title != "风" || !s.HasLyrics {
		t.Fatal(e, s)
	}
	if _, _, err := Save(t.Context(), r, Patch{ChangeCover: true, Cover: cover(t)}, false); err == nil {
		t.Fatal("accepted cover")
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"海"}, "LYRICS": nil}}, false)
	if e != nil || r.Tags.First("LYRICS:TRANSLATION") != "Rain" || r.Title != "海" {
		t.Fatal(e, r.Tags)
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.HasSuffix(raw, b[52:]) || !bytes.Contains(raw, []byte("track number\x005\x00")) {
		t.Fatal("chunk changes")
	}
	if _, e = Read(fixture(t, "caf", b[:len(b)-1])); e == nil {
		t.Fatal("truncated CAF")
	}
}
