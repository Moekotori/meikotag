package media

import (
	"bytes"
	"errors"
	"math"
	"math/bits"
	"os"
	"slices"
	"testing"

	"meikotag/internal/dsd"
)

func sacdFixture() []byte {
	b := make([]byte, 525*sector)
	h := b[masterOffset:]
	copy(h, "SACDMTOC")
	be.PutUint16(h[16:], 2)
	be.PutUint16(h[18:], 1)
	be.PutUint16(h[120:], 2024)
	be.PutUint32(h[64:], 520)
	text := h[sector:]
	copy(text, "SACDText")
	be.PutUint16(text[16:], 48)
	be.PutUint16(text[18:], 72)
	copy(text[48:], "An album")
	copy(text[72:], "A singer")
	area := b[520*sector:]
	copy(area, "TWOCHTOC")
	area[32], area[64], area[65], area[69] = 2, 42, 12, 10
	return b
}

func TestDiscTagsLeaveSourceUntouched(t *testing.T) {
	for _, ext := range []string{"dsd", "iso"} {
		t.Run(ext, func(t *testing.T) {
			b := sound
			if ext == "iso" {
				b = sacdFixture()
			}
			path := fixture(t, ext, b)
			if !DiscImage(path) {
				t.Fatal("not recognized")
			}
			old, e := Read(path)
			if e != nil || !old.ExternalTags() {
				t.Fatal(old.Format, e)
			}
			if ext == "iso" && (old.Album != "An album" || old.Artist != "A singer" || old.Millis != 2532000 || old.Tags.First("TRACKTOTAL") != "10") {
				t.Fatal(old.Summary, old.Tags)
			}
			p := Patch{Tags: Tags{"TITLE": {"A"}, "LYRICS": {"main", "more"}}, ChangeCover: true, Cover: cover(t)}
			if ext == "dsd" {
				p.Tags["DSD_RATE"] = []string{"2822400"}
				p.Tags["DSD_LAYOUT"] = []string{"MSB"}
				p.Tags["DSD_CHANNELS"] = []string{"2"}
			}
			written, first, e := Save(t.Context(), old, p, true)
			if e != nil {
				t.Fatal(e)
			}
			if written.Title != "A" || !bytes.Equal(written.Cover, p.Cover) || !slices.Equal(written.Tags["LYRICS"], p.Tags["LYRICS"]) {
				t.Fatal(written.Tags)
			}
			if ext == "dsd" && written.Rate != 2822400 {
				t.Fatal(written.Summary)
			}
			if _, _, e = Save(t.Context(), old, p, false); !errors.Is(e, ErrChanged) {
				t.Fatal("stale edit", e)
			}
			if _, e = Restore(first); e != nil {
				t.Fatal(e)
			}
			if _, e = os.Stat(TagPath(path)); !errors.Is(e, os.ErrNotExist) {
				t.Fatal(e)
			}
			written, _, e = Save(t.Context(), old, p, true)
			if e != nil {
				t.Fatal(e)
			}
			written.CompactArtwork()
			_, second, e := Save(t.Context(), written, Patch{Tags: Tags{"TITLE": {"B"}}}, true)
			if e != nil {
				t.Fatal(e)
			}
			restored, e := Restore(second)
			if e != nil || restored.Title != "A" || !bytes.Equal(restored.Cover, p.Cover) {
				t.Fatal(e, restored.Tags)
			}
			if info, e := Probe(path); e != nil || !info.HasCover || !info.HasLyrics || info.Title != "A" {
				t.Fatal(e, info)
			}
			data, _ := os.ReadFile(path)
			if !bytes.Equal(data, b) {
				t.Fatal("modified source")
			}
			data[0] ^= 1
			if e = os.WriteFile(path, data, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = Read(path); e == nil {
				t.Fatal("applied sidecar to a different file")
			}
		})
	}
	plain := fixture(t, "iso", sound)
	if DiscImage(plain) {
		t.Fatal("accepted a data image")
	}
	if _, e := Read(plain); e == nil {
		t.Fatal("data ISO")
	}
	path := fixture(t, "dsd", dsfFixture())
	if v, e := Read(path); e != nil || v.Format != "DSF" || v.ExternalTags() {
		t.Fatal("actual DSF misdetected", e)
	}
}

func TestNativeDSDInterleaveAndSeek(t *testing.T) {
	dsf, dff := dsfFixture(), dffFixture(false)
	// Feed the same stereo data through planar LSB-first DSF and
	// interleaved MSB-first DFF. Include deliberately distinct channels.
	at := bytes.LastIndex(dff, sound)
	if at < 0 {
		t.Fatal("invalid fixture")
	}
	for ch := range 2 {
		for i := range 4096 {
			v := byte(i*41 + ch*127)
			if ch == 0 {
				v |= 0xc0
			} else {
				v &= 0x3f
			}
			dff[at+2*i+ch] = v
			dsf[len(dsf)-8192+4096*ch+i] = bits.Reverse8(v)
		}
	}
	var reference []float32
	for i, file := range []string{fixture(t, "dsf", dsf), fixture(t, "dff", dff)} {
		r, e := Read(file)
		if e != nil {
			t.Fatal(e)
		}
		dec, e := dsd.Open(t.Context(), file, r.Stream)
		if e != nil {
			t.Fatal(e)
		}
		defer dec.Close()
		samples := make([]float32, dec.Len()*2)
		n, e := dec.Read(samples)
		if e != nil || n != 1024 || math.Abs(float64(samples[20]-samples[21])) < .0001 {
			t.Fatal(e, n, samples[:4])
		}
		if err := dec.SetPosition(315); err != nil {
			t.Fatal(err)
		}
		sub := make([]float32, 124)
		if n, e := dec.Read(sub); n != 124 || e != nil || !slices.Equal(sub, samples[630:754]) {
			t.Fatal("seek", e, n)
		}
		if i == 0 {
			reference = samples
		} else if !slices.Equal(reference, samples) {
			t.Fatal("bit or channel order")
		}
	}
}
