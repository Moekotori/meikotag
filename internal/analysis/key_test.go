package analysis

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestKeyEstimation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		root  int
		minor bool
	}{{"C", 0, false}, {"F#", 6, false}, {"Am", 9, true}, {"Ebm", 3, true}} {
		weights := [12]float64{7, 0, 2, 0, 4, 2, 0, 5, 0, 2, 0, 1}
		if tc.minor {
			weights = [12]float64{7, 0, 2, 5, 0, 2, 0, 4, 2, 0, 2, 0}
		}
		var a keyAnalyzer
		for i, x := range weights {
			a.hist[(i+tc.root)%12] = x
			a.voiced += int(x)
		}
		a.frames = a.voiced
		if key, score := a.estimate(); key != tc.name || score < .75 {
			t.Fatal(tc.name, key, score)
		}
	}
	var a keyAnalyzer
	buf := make([]byte, 2*fftSize)
	for range 25 {
		a.Write(buf)
	}
	if k, c := a.estimate(); k != "" || c != 0 {
		t.Fatal("silence", k)
	}
	for i := 0; i < fftSize; i++ {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(int16(math.Sin(2*math.Pi*440*float64(i)/8000)*10000)))
	}
	for range 20 {
		a.Write(buf[:17])
		a.Write(buf[17:])
	}
	if k, _ := a.estimate(); k != "" || a.hist[9] < 19 {
		t.Fatal("single frequency", k, a.hist)
	}
}
