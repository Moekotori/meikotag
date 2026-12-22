package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, ext string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "海と風."+ext)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func cover(t *testing.T) []byte {
	t.Helper()
	i := image.NewRGBA(image.Rect(0, 0, 4, 4))
	i.Set(0, 0, color.RGBA{17, 22, 143, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, i); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var sound = bytes.Repeat([]byte{0x25, 0x11, 0xfa, 0xcc, 0xd8, 0x02, 0x33, 0x99}, 1024)
var other = []byte("preserved-private-block")

func waveFixture(kind string) []byte {
	var order byteOrder = le
	if kind == "RIFX" {
		order = be
	}
	var out []byte
	wide := kind == "riff"
	large := kind == "RF64" || kind == "BW64"
	if wide {
		out = append([]byte("riff"), 0x2e, 0x91, 0xcf, 0x11, 0xa5, 0xd6, 0x28, 0xdb, 0x04, 0xc1, 0, 0)
		out = le.AppendUint64(out, 0)
		out = append(out, "wave"...)
		out = append(out, waveTail...)
	} else {
		out = append([]byte(kind), 0, 0, 0, 0)
		out = append(out, "WAVE"...)
	}
	chunk := func(k string, b []byte) {
		out = append(out, k...)
		if wide {
			out = append(out, waveTail...)
			out = le.AppendUint64(out, uint64(24+len(b)))
		} else if large && k == "data" {
			out = append(out, 255, 255, 255, 255)
		} else {
			out = order.AppendUint32(out, uint32(len(b)))
		}
		out = append(out, b...)
		for (wide && len(out)%8 != 0) || len(out)%2 != 0 {
			out = append(out, 0)
		}
	}
	if large {
		ds := le.AppendUint64(make([]byte, 8), uint64(len(sound)))
		chunk("ds64", append(ds, make([]byte, 12)...))
	}
	fmtb := order.AppendUint16(nil, 1)
	fmtb = order.AppendUint16(fmtb, 2)
	fmtb = order.AppendUint32(fmtb, 44100)
	fmtb = order.AppendUint32(fmtb, 176400)
	fmtb = order.AppendUint16(fmtb, 4)
	fmtb = order.AppendUint16(fmtb, 16)
	chunk("fmt ", fmtb)
	bwf := make([]byte, 602)
	copy(bwf, "broadcast")
	copy(bwf[256:], "Radio")
	chunk("bext", bwf)
	chunk("JUNK", other)
	b := order.AppendUint32([]byte("INFOINAM"), 4)
	b = append(b, "old\x00IXYZ"...)
	b = order.AppendUint32(b, 4)
	chunk("LIST", append(b, "XYZ\x00"...))
	chunk("data", sound)
	if large {
		le.PutUint32(out[4:], 0xffffffff)
		le.PutUint64(out[20:], uint64(len(out)-8))
	} else if wide {
		le.PutUint64(out[16:], uint64(len(out)))
	} else {
		order.PutUint32(out[4:], uint32(len(out)-8))
	}
	return out
}
func dsfFixture() []byte {
	h := le.AppendUint64([]byte("DSD "), 28)
	h = append(h, make([]byte, 16)...)
	h = append(h, "fmt "...)
	h = le.AppendUint64(h, 52)
	for _, v := range []uint32{1, 0, 2, 2, 2822400, 1, 32768, 0, 4096, 0} {
		h = le.AppendUint32(h, v)
	}
	h = append(h, "data"...)
	h = le.AppendUint64(h, uint64(12+len(sound)))
	h = append(h, sound...)
	le.PutUint64(h[12:], uint64(len(h)))
	return h
}
func dffFixture(nested bool) []byte {
	chunk := func(k string, b []byte) []byte {
		h := be.AppendUint64([]byte(k), uint64(len(b)))
		h = append(h, b...)
		if len(h)%2 != 0 {
			h = append(h, 0)
		}
		return h
	}
	prop := append([]byte("SND "), chunk("FS  ", be.AppendUint32(nil, 2822400))...)
	prop = append(prop, chunk("CHNL", append([]byte{0, 2}, "SLFTSRGT"...))...)
	prop = append(prop, chunk("CMPR", []byte("DSD \x0enot compressed"))...)
	if nested {
		prop = append(prop, chunk("ID3 ", []byte("ID3\x03\x00\x00\x00\x00\x00\x00"))...)
	}
	body := append([]byte("DSD "), chunk("FVER", []byte{1, 5, 0, 0})...)
	body = append(body, chunk("PROP", prop)...)
	body = append(body, chunk("JUNK", other)...)
	body = append(body, chunk("DSD ", sound)...)
	return chunk("FRM8", body)
}
func takFixture() []byte {
	b := le.AppendUint64(nil, uint64(44100)<<14)
	b = append(b, make([]byte, 6)...)
	le.PutUint32(b[6:], uint32((44100-6000)<<4|8<<22|1<<27))
	out := append([]byte("tBaK\x01\x0e\x00\x00"), b...)
	out = append(out, 0, 0, 0, 0)
	return append(out, sound...)
}
func flacFixture() []byte {
	b := append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 34)...)
	be.PutUint64(b[18:], uint64(44100)<<44|1<<41|15<<36|44100)
	b = append(b, 130, 0, 0, byte(len(other)))
	b = append(b, other...)
	return append(b, sound...)
}
func TestMPEGLayerOne(t *testing.T) {
	// 128 kbps, 44.1 kHz, no bit allocation (silence).
	frame := append([]byte{0xff, 0xff, 0x40, 0x00}, make([]byte, 132)...)
	path := fixture(t, "mp1", bytes.Repeat(frame, 80))
	r, err := Read(path)
	if err != nil || r.Rate != 44100 {
		t.Fatal(err, r.Summary)
	}
	r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"LYRICS": {"[00:00.000]静"}}}, false)
	if err != nil || !r.HasLyrics {
		t.Fatal(err, r.Summary)
	}
}

func TestContainers(t *testing.T) {
	for _, tc := range []struct {
		ext, kind string
		data      []byte
		rate      int
	}{
		{"wav", "RIFF", waveFixture("RIFF"), 44100}, {"wav", "RIFX", waveFixture("RIFX"), 44100},
		{"wav", "RF64", waveFixture("RF64"), 44100}, {"bw64", "BW64", waveFixture("BW64"), 44100},
		{"w64", "Wave64", waveFixture("riff"), 44100}, {"dsf", "DSF", dsfFixture(), 2822400},
		{"dff", "DFF", dffFixture(false), 2822400}, {"dff", "DFF-Nested", dffFixture(true), 2822400},
		{"tak", "TAK", takFixture(), 44100}, {"flac", "FLAC", flacFixture(), 44100},
		{"fla", "FLA", flacFixture(), 44100}, {"bwf", "BWF", waveFixture("RIFF"), 44100},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			path := fixture(t, tc.ext, tc.data)
			old, e := Read(path)
			if e != nil || old.Rate != tc.rate || old.Channels != 2 {
				t.Fatalf("read %v rate %d channels %d", e, old.Rate, old.Channels)
			}
			p := Patch{Tags: Tags{"ARTIST": {"A", "B"}, "TITLE": {"月光の海"}, "LYRICS": {"[00:01.200]潮起\n[00:03.030]潮落"}, "LYRICS:TRANSLATION": {"Tide"}, "X-FOO": {"01"}}, ChangeCover: true, Cover: cover(t)}
			if old.SupportsSYLT() {
				p.Tags["SYLT:zho:同步"] = []string{"[00:00.100]蓝\n[00:00.940]天"}
			}
			if old.Tags.First("BWF_DESCRIPTION") != "" {
				if old.Title != "old" {
					t.Fatal("missing INFO title")
				}
				p.Tags["BWF_DESCRIPTION"] = []string{"Take 2"}
			}
			r, receipt, e := Save(t.Context(), old, p, true)
			if e != nil {
				t.Fatal(e)
			}
			s, e := Probe(path)
			if e != nil || s.Title != "月光の海" || !s.HasLyrics || !s.HasCover {
				t.Fatalf("probe %+v %v", s, e)
			}
			if thumb, err := ReadCover(path); err != nil || !bytes.Equal(thumb, p.Cover) {
				t.Fatalf("thumbnail differs from inline image %v", err)
			}
			b, _ := os.ReadFile(path)
			if bytes.Count(b, sound) != 1 || bytes.Contains(tc.data, other) && !bytes.Contains(b, other) || bytes.Contains(tc.data, []byte("IXYZ")) && !bytes.Contains(b, []byte("XYZ\x00")) {
				t.Fatal("audio or unknown block changed")
			}
			if tc.kind == "DSF" && (le.Uint64(b[12:]) != uint64(len(b)) || le.Uint64(b[20:]) != uint64(len(tc.data))) {
				t.Fatal("invalid DSF offsets")
			}
			if strings.HasPrefix(tc.kind, "DFF") && be.Uint64(b[4:]) != uint64(len(b)-12) {
				t.Fatal("bad FRM8 size")
			}
			if tc.kind == "DFF-Nested" {
				at := bytes.Index(b, []byte("PROP"))
				if at < 0 || at+12+int(be.Uint64(b[at+4:])) != bytes.Index(b, []byte("JUNK")) {
					t.Fatal("bad PROP length")
				}
			}
			if tc.ext == "tak" && r.Millis != 1000 {
				t.Fatal(r.Millis)
			}
			if _, _, e = Save(t.Context(), old, p, true); !errors.Is(e, ErrChanged) {
				t.Fatalf("expected external conflict, got %v", e)
			}
			_, e = Restore(receipt)
			if e != nil {
				t.Fatal(e)
			}
			b, _ = os.ReadFile(path)
			if !bytes.Equal(b, tc.data) {
				t.Fatal("restore changed bytes")
			}
			r, _, e = Save(t.Context(), old, p, false)
			if e != nil {
				t.Fatal(e)
			}
			r, _, e = Save(t.Context(), r, Patch{ChangeCover: true, Tags: Tags{"LYRICS": nil, "TITLE": nil, "LYRICS:TRANSLATION": nil}}, false)
			if e != nil || r.Title != "" || r.HasCover || r.Tags.First("LYRICS") != "" || !slices.Equal(r.Tags["ARTIST"], []string{"A", "B"}) {
				t.Fatalf("remove: %v", e)
			}
		})
	}
}

func TestFailedReplacePreservesUndo(t *testing.T) {
	data := waveFixture("RIFF")
	path := fixture(t, "wav", data)
	first, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	current, receipt, err := Save(t.Context(), first, Patch{Tags: Tags{"TITLE": {"第一次保存"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	// A missing temporary file simulates a failure at the last possible step.
	r := Receipt{Path: path, Backup: receipt.Backup, Before: current.Stamp}
	if err = replaceVerified(t.Context(), path+".missing", r); err == nil {
		t.Fatal("replacement should fail")
	}
	if _, err = Restore(receipt); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("previous undo was lost", err)
	}
}

func TestUnpaddedAndTruncated(t *testing.T) {
	b := waveFixture("RIFF")
	b = b[:len(b)-1]
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	le.PutUint32(b[len(b)-len(sound)-3:], uint32(len(sound)-1))
	file := fixture(t, "wav", b)
	r, e := Read(file)
	if e != nil {
		t.Fatal(e)
	}
	p := Patch{Tags: Tags{"TITLE": {"ok"}}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Save(ctx, r, p, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err := Save(t.Context(), r, p, false); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ext string
		b   []byte
	}{{"dsf", dsfFixture()}, {"dff", dffFixture(true)}, {"wav", waveFixture("RIFF")}} {
		if _, err := Read(fixture(t, tc.ext, tc.b[:len(tc.b)-9])); err == nil {
			t.Fatalf("accepted truncated %s", tc.ext)
		}
	}
}
