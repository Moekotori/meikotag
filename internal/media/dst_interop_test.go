package media

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meikotag/internal/dsd"
)

// MEIKOTAG_DST_SAMPLES contains *.dff and losslessly encoded *-dst.dff
// pairs, generated from short synthetic signals by an independent encoder.
func TestDSTFileInterop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_DST_SAMPLES")
	if dir == "" {
		t.Skip("requires paired DSDIFF samples")
	}
	files, e := filepath.Glob(filepath.Join(dir, "*-dst.dff"))
	if e != nil || len(files) == 0 {
		t.Fatal(e)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, e := Read(path[:len(path)-8] + ".dff")
			if e != nil {
				t.Fatal(e)
			}
			want, e := dsd.Open(t.Context(), src.Path, src.Stream)
			if e != nil {
				t.Fatal(e)
			}
			defer want.Close()
			b, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			rec, e := Read(fixture(t, "dff", b))
			if e != nil || rec.Codec != "DST" || rec.Millis != src.Millis {
				t.Fatal(e, rec.Summary, src.Millis)
			}
			after, receipt, e := Save(t.Context(), rec, Patch{Tags: Tags{"TITLE": {"流星"}}}, true)
			if e != nil || after.Title != "流星" {
				t.Fatal(e)
			}
			check := func(got *dsd.Decoder, e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
				defer got.Close()
				if got.Len() != want.Len() {
					t.Fatal(got.Len(), want.Len())
				}
				a, c := make([]float32, 1482), make([]float32, 1482)
				for _, at := range []int64{0, want.Len() - 10, want.Len() / 2, 3, 0} {
					if e = got.SetPosition(at); e != nil {
						t.Fatal(e)
					}
					if e = want.SetPosition(at); e != nil {
						t.Fatal(e)
					}
					n, x := got.Read(a)
					m, y := want.Read(c)
					if x != nil || y != nil || n != m || !slices.Equal(a[:n], c[:m]) {
						t.Fatalf("position %d %v %v %d %d", at, x, y, n, m)
					}
				}
			}
			check(dsd.OpenDST(t.Context(), after.Path, after.Stream))
			after.Stream.Index = 0
			check(dsd.OpenDST(t.Context(), after.Path, after.Stream))
			if _, e = Restore(receipt); e != nil {
				t.Fatal(e)
			}
			if src.Channels == 2 || src.Channels == 6 {
				image := dstImage(t, b, after)
				r, e := Read(fixture(t, "iso", image))
				if e != nil || r.Codec != "DST" {
					t.Fatal(e)
				}
				check(dsd.OpenDisc(t.Context(), r.Path, r.Stream, true))
			}
		})
	}
}

func dstImage(t *testing.T, b []byte, r Record) []byte {
	t.Helper()
	const base = 525
	frames := int(r.Stream.Samples / 37632)
	out := sacdFixture()
	h := out[sector*520:]
	be.PutUint16(h[10:], 5)
	h[20], h[21], h[32], h[64], h[65], h[66] = 4, 0, byte(r.Channels), 0, byte(frames/75), byte(frames%75)
	if r.Channels == 6 {
		copy(h, "MULCHTOC")
	}
	be.PutUint32(h[72:], base)
	for k := range frames {
		i := bytes.Index(b, []byte("DSTF"))
		if i < 0 {
			t.Fatal("missing audio frame")
		}
		n := int(be.Uint64(b[i+4:]))
		data := b[i+12 : i+12+n]
		b = b[i+12+n:]
		for j := 0; len(data) > 0; j++ {
			var sec [sector]byte
			sec[0] = 1<<5 | 1
			at := 3
			count := min(len(data), 2000)
			fields := uint16(2<<11 | count)
			if j == 0 {
				fields |= 0x8000
				sec[0] |= 4
				sec[4], sec[5], sec[6] = byte(k/75), byte(k%75), byte((n+1999)/2000)<<2
				if r.Channels == 6 {
					sec[6] |= 2
				}
				at += 4
			}
			be.PutUint16(sec[1:], fields)
			copy(sec[at:], data[:count])
			data = data[count:]
			out = append(out, sec[:]...)
		}
	}
	be.PutUint32(out[520*sector+76:], uint32(len(out)/sector-1))
	return out
}

func TestDSTIndexAfterTagGrowth(t *testing.T) {
	chunk := func(name string, payload []byte) []byte {
		return append(be.AppendUint64([]byte(name), uint64(len(payload))), payload...)
	}
	src := dffFixture(true)
	src = src[:bytes.LastIndex(src, []byte("DSD "))]
	base := len(src) + 12
	frames := chunk("FRTE", []byte{0, 0, 0, 2, 0, 75})
	frames = append(frames, chunk("DSTF", []byte{0, 1})...)
	frames = append(frames, chunk("DSTF", []byte{2, 3})...)
	src = append(src, chunk("DST ", frames)...)
	for _, first := range []int{18, 30, base + 18, base + 30, 45} {
		table := be.AppendUint32(be.AppendUint64(nil, uint64(first)), 2)
		table = be.AppendUint32(be.AppendUint64(table, uint64(first+14)), 2)
		input := append(src[:len(src):len(src)], chunk("DSTI", table)...)
		be.PutUint64(input[4:], uint64(len(input)-12))
		rec, e := Read(fixture(t, "dff", input))
		if e != nil || rec.Stream.Offset != int64(base) {
			t.Fatal(e, rec.Stream)
		}
		next, _, e := Save(t.Context(), rec, Patch{Tags: Tags{"TITLE": {"Longer title"}}}, false)
		if first == 45 {
			if e == nil {
				t.Fatal("unrecognized address convention should not be rewritten")
			}
			continue
		}
		if e != nil || next.Stream.Offset <= int64(base) {
			t.Fatal(first, e, next.Stream)
		}
		raw, e := os.ReadFile(rec.Path)
		if e != nil {
			t.Fatal(e)
		}
		want := first
		if first > base {
			want += int(next.Stream.Offset) - base
		}
		got := raw[next.Stream.Index:]
		if int(be.Uint64(got)) != want || int(be.Uint64(got[12:])) != want+14 || !bytes.Equal(raw[next.Stream.Offset:next.Stream.Offset+int64(len(frames))], frames) {
			t.Fatalf("index %d: %x", first, got)
		}
	}
}
