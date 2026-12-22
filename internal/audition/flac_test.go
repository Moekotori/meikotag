package audition

import (
	"crypto/sha256"
	"encoding/binary"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/flac"
)

// Exercise the native build and upstream decoder with identical non-silent
// stereo samples. Never open the output device for decoder tests.
func testFLAC(t testing.TB) audio.Decoder {
	t.Helper()
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 to generate audio")
	}
	path := filepath.Join(t.TempDir(), "stereo.flac")
	if out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i",
		"aevalsrc=sin(2*PI*440*t)*0.2|sin(2*PI*196*t)*0.4:s=48000:d=6", "-sample_fmt", "s32", "-c:a", "flac", path).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	d, err := flac.NewDecoder(f)
	if err != nil {
		t.Fatal(err)
	}
	if d.Len() != 288000 || d.SampleRate() != 48000 || d.Channels() != 2 {
		t.Fatal("unexpected FLAC format")
	}
	return d
}

func TestFLACReadAndSeek(t *testing.T) {
	d := testFLAC(t)
	buf := make([]float32, 1733*2)
	var samples []float32
	for {
		n, err := d.Read(buf)
		samples = append(samples, buf[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 || len(samples) > 576000 {
			t.Fatal(n, err)
		}
	}
	if len(samples) != 576000 || samples[2] == samples[3] {
		t.Fatal("wrong frame count or channels")
	}
	data := make([]byte, 4*len(samples))
	for i, sample := range samples {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(sample))
	}
	t.Logf("PCM SHA-256 %x", sha256.Sum256(data))
	for _, pos := range []int64{287998, 273, 54031, 0, 9199} {
		if err := d.SetPosition(pos); err != nil {
			t.Fatal(err)
		}
		off := 2 * int(pos)
		until := min(off+3*len(buf), len(samples))
		for off < until {
			n, err := d.Read(buf[:min(len(buf), until-off)])
			if err != nil || n == 0 || !slices.Equal(buf[:n], samples[off:off+n]) {
				t.Fatalf("seek %d, offset %d: %d samples %v", pos, off, n, err)
			}
			off += n
		}
	}
}

func BenchmarkFLACSixSeconds(b *testing.B) {
	d := testFLAC(b)
	buf := make([]float32, 4096)
	b.ReportAllocs()
	for b.Loop() {
		if err := d.SetPosition(0); err != nil {
			b.Fatal(err)
		}
		for left := 576000; left > 0; {
			n, err := d.Read(buf)
			if err != nil || n == 0 || n > left {
				b.Fatal(n, err)
			}
			left -= n
		}
	}
}
