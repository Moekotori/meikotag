package media

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Optional short interop check with real elementary streams. No actual
// player, audio device or user data is needed.
func TestExtraAudioInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 with ffmpeg available")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, tc := range []struct {
		ext, codec, mux string
		rate, channels  int
	}{
		{"au", "pcm_s24be", "au", 48000, 2},
		{"snd", "pcm_mulaw", "au", 8000, 1},
		{"voc", "pcm_u8", "voc", 8000, 1},
		{"amr", "libopencore_amrnb", "amr", 8000, 1},
		{"awb", "libvo_amrwbenc", "amr", 16000, 1},
		{"ac3", "ac3", "ac3", 44100, 2},
		{"eac3", "eac3", "eac3", 48000, 6},
		{"ec3", "eac3", "eac3", 48000, 2},
		{"dts", "dca", "dts", 48000, 2},
		{"adx", "adpcm_adx", "adx", 44100, 2},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "录音."+tc.ext)
			rate := strconv.Itoa(tc.rate)
			cmd := exec.CommandContext(ctx, "ffmpeg", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "sine=sample_rate="+rate+":duration=0.14", "-ac", strconv.Itoa(tc.channels), "-c:a", tc.codec, "-strict", "-2", "-metadata", "title=Test", "-f", tc.mux, path)
			if output, e := cmd.CombinedOutput(); e != nil {
				t.Fatalf("%v %s", e, output)
			}
			r, e := Read(path)
			if e != nil || r.Channels != tc.channels || r.Rate != tc.rate || r.Millis < 130 || r.Millis > 205 || !r.ExternalTags() {
				t.Fatalf("%v %+v %d %s", e, r.Summary, r.Channels, r.Codec)
			}
			if tc.mux == "au" {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				d, err := OpenPCM(f)
				if err != nil {
					t.Fatal(err)
				}
				samples := make([]float32, 64)
				if n, e := d.Read(samples); n <= 1 || e != nil || samples[2] == 0 {
					t.Fatal(n, e, samples[:4])
				}
			}
			before, _ := os.ReadFile(path)
			after, rec, e := Save(ctx, r, Patch{Tags: Tags{"TITLE": {"跨格式 🎶"}, "LYRICS": {"[00:01.00]春"}}}, true)
			if e != nil || after.Title != "跨格式 🎶" || !after.HasLyrics {
				t.Fatal(e, after.Summary)
			}
			if back, err := Restore(rec); err != nil || back.Revision != r.Revision {
				t.Fatal(err, back.Summary)
			}
			now, _ := os.ReadFile(path)
			if !bytes.Equal(before, now) {
				t.Fatal("source changed")
			}
		})
	}
}
