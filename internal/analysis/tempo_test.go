package analysis

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestPulse(t *testing.T) {
	for _, tempo := range []float64{0, 75, 90, 105, 120, 128, 137, 150, 165, 180, 200} {
		var p pulse
		b := make([]byte, 8000*2*16)
		for i := 0; i < len(b)/2; i++ {
			s := float64(i) / 8000
			v := 0.
			if tempo != 0 {
				phase := math.Mod(s, 60/tempo)
				v = math.Sin(2*math.Pi*98*phase) * math.Exp(-phase*35)
			}
			binary.LittleEndian.PutUint16(b[2*i:], uint16(int16(v*30000)))
		}
		p.Write(b[:17])
		p.Write(b[17:])
		got, conf, offset := p.estimate()
		if math.Abs(got-tempo) > .5 || tempo > 0 && conf < .68 {
			t.Errorf("tempo %v got %v conf %v offset %v", tempo, got, conf, offset)
		}
	}
}

func BenchmarkPulse90s(b *testing.B) {
	pcm := make([]byte, 90*8000*2)
	for i := 0; i < len(pcm)/2; i++ {
		phase := float64(i%4000) / 8000
		s := math.Sin(2*math.Pi*98*phase) * math.Exp(-phase*35)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(s*30000)))
	}
	b.ReportAllocs()
	for b.Loop() {
		var p pulse
		p.Write(pcm)
		if bpm, _, _ := p.estimate(); bpm != 120 {
			b.Fatal(bpm)
		}
	}
}
