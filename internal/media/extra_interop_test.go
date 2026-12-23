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
		{"sox", "pcm_s32le", "sox", 8000, 1},
		{"ircam", "pcm_s16le", "ircam", 8000, 1},
		{"rso", "pcm_u8", "rso", 8000, 1},
		{"sbc", "sbc", "sbc", 44100, 1},
		{"lc3", "liblc3", "lc3", 48000, 1},
		{"ilbc", "libilbc", "ilbc", 8000, 1},
		{"latm", "aac", "latm", 44100, 1},
		{"gsm", "libgsm", "gsm", 8000, 1},
		{"truehd", "truehd", "truehd", 48000, 2},
		{"mlp", "mlp", "mlp", 48000, 2},
		{"mmf", "adpcm_yamaha", "mmf", 8000, 1},
		{"kvag", "adpcm_ima_ssi", "kvag", 22050, 1},
		{"alp", "adpcm_ima_alp", "alp", 22050, 1},
		{"apm", "adpcm_ima_apm", "apm", 22050, 1},
		{"ast", "pcm_s16be_planar", "ast", 32000, 2},
		{"rm", "real_144", "rm", 8000, 1},
		{"spdif", "ac3", "spdif", 48000, 2},
		{"aud", "adpcm_ima_ws", "wsaud", 22050, 1},
		{"c2", "libcodec2", "codec2", 8000, 1},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "录音."+tc.ext)
			rate := strconv.Itoa(tc.rate)
			cmd := exec.CommandContext(ctx, "ffmpeg", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "sine=sample_rate="+rate+":duration=0.14", "-ac", strconv.Itoa(tc.channels), "-c:a", tc.codec, "-strict", "-2", "-metadata", "title=Test", "-f", tc.mux, path)
			if output, e := cmd.CombinedOutput(); e != nil {
				t.Fatalf("%v %s", e, output)
			}
			r, e := Read(path)
			lo, hi := int64(130), int64(205)
			switch tc.ext {
			case "mmf":
				hi = 300 // padded Yamaha ADPCM blocks
			case "sbc":
				lo = 135
			}
			if e != nil || r.Channels != tc.channels || r.Rate != tc.rate || r.Millis < lo || r.Millis > hi || !r.ExternalTags() {
				t.Fatalf("%v %+v %d %s", e, r.Summary, r.Channels, r.Codec)
			}
			if tc.mux == "au" || StudioPCM(r.Format) {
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
