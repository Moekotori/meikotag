package analysis

import (
	"math"
	"testing"
)

func TestAlbumGate(t *testing.T) {
	var m AlbumMeter
	if _, _, err := m.Result(); err == nil {
		t.Fatal("empty album")
	}
	for _, l := range []struct {
		lu   int
		n    uint32
		peak float64
	}{{-10, 1, .5}, {-20, 3, 1.2}, {-50, 1, .1}} {
		v := &Loudness{Integrated: float64(l.lu), Peak: l.peak}
		v.Momentary[(l.lu+70)*10] = l.n
		if err := m.Add(v); err != nil {
			t.Fatal(err)
		}
	}
	lu, peak, err := m.Result()
	if err != nil || math.Abs(lu-10*math.Log10(.13/4)) > 1e-7 || peak != 1.2 {
		t.Fatal(lu, peak, err)
	}
	if m.Add(nil) == nil || m.Add(&Loudness{Peak: .3}) == nil {
		t.Fatal("expected incomplete meter failure")
	}
}
