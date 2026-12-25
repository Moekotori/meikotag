package analysis

import (
	"bytes"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMeasurePair(t *testing.T) {
	decoder, err := Decoder()
	if err != nil {
		t.Skip(err)
	}
	ctx := t.Context()
	dir := t.TempDir()
	paths := [2]string{filepath.Join(dir, "长音轨.flac"), filepath.Join(dir, "短音轨.wav")}
	// Different lengths, sample rates, channel layouts, tempi and peaks.
	// The loudest part of track 0 starts after the BPM pipe stops.
	for i, spec := range []struct{ signal, channels string }{
		{`aevalsrc=(0.08+0.8*gte(t\,92))*sin(2*PI*100*t)*exp(-35*mod(t\,0.5)):s=16000:d=94.2`, "1"},
		{`aevalsrc=0.32*sin(2*PI*150*t)*exp(-35*mod(t\,0.4)):s=44100:d=13.73`, "2"},
	} {
		cmd := exec.CommandContext(ctx, decoder, "-v", "error", "-f", "lavfi", "-i", spec.signal, "-ac", spec.channels, paths[i])
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	var want [2]Result
	for i, path := range paths {
		want[i], err = Measure(ctx, decoder, path, true, true)
		if err != nil || want[i].Loudness == nil || math.Abs(want[i].BPM-float64(120+30*i)) > 0.1 {
			t.Fatal(i, want[i].BPM, err)
		}
	}
	if want[0].Loudness.Peak < 0.6 {
		t.Fatal("missing late peak")
	}
	for _, mode := range []string{"both", "loud", "bpm"} {
		bpm, loud := mode != "loud", mode != "bpm"
		got, err := MeasurePair(ctx, decoder, paths, bpm, loud)
		if err != nil {
			t.Fatal(mode, err)
		}
		for i, r := range got {
			if bpm && r.BPM != want[i].BPM || !bpm && r.BPM != 0 || loud != (r.Loudness != nil) {
				t.Fatal(mode, i, r.BPM, r.Loudness != nil)
			}
			if loud {
				a, b := r.Loudness, want[i].Loudness
				if a.Integrated != b.Integrated || a.Peak != b.Peak || a.Range != b.Range {
					t.Fatal(mode, i, a.Integrated, b.Integrated, a.Peak, b.Peak, a.Range, b.Range)
				}
				if a.Momentary != b.Momentary || a.Short != b.Short {
					t.Fatal(mode, i, "histogram mismatch")
				}
			}
		}
	}
}

func TestPairRejectsAmbiguousOutput(t *testing.T) {
	for _, data := range []string{
		"[ametadata@mt0 @ x] frame:0\n[ametadata@mt0 @ x] lavfi.r128.S=-10\n",
		"[ametadata@mt1 @ x] frame:2\n",
		"[ebur128@mt1 @ x] Summary:\n[ebur128@mt0 @ x] Summary:\n",
	} {
		var p pairMeter
		p.Write([]byte(data[:5]))
		p.Write([]byte(data[5:]))
		if !p.invalid || p.complete() {
			t.Fatal("accepted inconsistent measurements")
		}
	}
	for _, chunk := range []string{"02wb", "00wb\x02\x00\x00\x00\x01", "01wb\xff\xff\xff\xff"} {
		buf := bytes.NewBufferString("RIFF\xff\xff\xff\xffAVI LIST\xff\xff\xff\xffmovi" + chunk)
		if readPairPCM(buf, &[2]pulse{}) == nil {
			t.Fatal("accepted invalid audio pipe")
		}
	}
}
