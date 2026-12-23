package media

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"meikotag/internal/dsd"
)

// Synthetic stereo area with padding, a supplementary packet, a timecode
// offset, and audio frames that span several sectors.
func testArea(frames int, dst bool) ([]byte, []byte) {
	const base = 525
	b := sacdFixture()
	area := b[520*sector:]
	be.PutUint16(area[10:], 5)
	area[20], area[21] = 4, 2
	if dst {
		area[21] = 0
	}
	area[64], area[65], area[66] = 0, byte(frames/75), byte(frames%75)
	be.PutUint32(area[72:], base)
	be.PutUint32(area[76:], base+uint32(frames*5)-1)
	raw := make([]byte, 0, frames*9408)
	for i := range frames {
		data := make([]byte, 9408)
		for j := range data {
			data[j] = byte(31*i + j*7 + j/13)
		}
		raw = append(raw, data...)
		if dst {
			data = append([]byte{0}, data...)
		}
		for part := range 5 {
			var sec [sector]byte
			sec[0] = 3 << 5
			if dst {
				sec[0]++
			}
			be.PutUint16(sec[1:], 3<<11|9)
			size := min(len(data), 1930)
			flags := uint16(2<<11 | size)
			at := 7
			if part == 0 {
				sec[0] |= 1 << 2
				flags |= 0x8000
				sec[at], sec[at+1], sec[at+2] = 0, byte((i+146)/75), byte((i+146)%75)
				at += 3
				if dst {
					sec[at] = 5 << 2
					at++
				}
			}
			at += 9
			be.PutUint16(sec[3:], flags)
			be.PutUint16(sec[5:], uint16(7<<11|(sector-at-size)))
			copy(sec[at:], data[:size])
			data = data[size:]
			b = append(b, sec[:]...)
		}
	}
	return b, raw
}

func TestDiscPreview(t *testing.T) {
	b, raw := testArea(91, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, e := Read(fixture(t, "iso", b))
	if e != nil {
		t.Fatal(e)
	}
	d, e := dsd.OpenDisc(ctx, r.Path, r.Stream, false)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	ref, e := dsd.Open(ctx, fixture(t, "dsd", raw), dsd.Stream{Rate: 2822400, Channels: 2, Block: 1, Size: int64(len(raw))})
	if e != nil {
		t.Fatal(e)
	}
	defer ref.Close()
	if d.Len() != ref.Len() || d.Len() != 91*588 {
		t.Fatalf("duration %d", d.Len())
	}
	a, c := make([]float32, 4030), make([]float32, 4030)
	for _, at := range []int64{0, 2015, 40*588 + 43, d.Len() - 49, 4, 7*588 - 3, 0} {
		if d.SetPosition(at) != nil || ref.SetPosition(at) != nil {
			t.Fatal("seek")
		}
		n, e := d.Read(a)
		m, x := ref.Read(c)
		if e != nil || x != nil || n != m || !slices.Equal(a[:n], c[:m]) {
			t.Fatalf("frame %d %d %d %v %v", at, n, m, e, x)
		}
	}
	cancel()
	if _, e = d.Read(a); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	b[525*sector+3] |= 7
	b[525*sector+4] = 255
	r, e = Read(fixture(t, "iso", b))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = dsd.OpenDisc(t.Context(), r.Path, r.Stream, false); e == nil {
		t.Fatal("accepted oversized packet")
	}

	b, raw = testArea(15, true)
	r, e = Read(fixture(t, "iso", b))
	if e != nil || r.Codec != "DST" {
		t.Fatal(e, r.Codec)
	}
	dst, e := dsd.OpenArea(t.Context(), r.Path, r.Stream, true)
	if e != nil {
		t.Fatal(e)
	}
	defer dst.Close()
	for _, i := range []int64{0, 1, 10, 12, 4, 14} {
		data, compressed, e := dst.Frame(i)
		if !compressed || e != nil || len(data) != 9409 || !slices.Equal(data[1:], raw[i*9408:(i+1)*9408]) {
			t.Fatalf("DST %d %v %d", i, e, len(data))
		}
	}
	if _, _, e = dst.Frame(15); e != io.EOF {
		t.Fatal(e)
	}
}
