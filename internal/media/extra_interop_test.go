package media

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"meikotag/internal/preview"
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
			if e != nil || r.Channels != tc.channels || r.Rate != tc.rate || r.Millis < lo || r.Millis > hi || !MayHaveCompanion(path) {
				t.Fatalf("%v %+v %d %s", e, r.Summary, r.Channels, r.Codec)
			}
			if tc.mux == "au" || StudioPCM(r.Format) {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				d, err := OpenPCM(f)
				if err != nil {
					f.Close()
					t.Fatal(err)
				}
				samples := make([]float32, 64)
				n, e := d.Read(samples)
				if err := d.Close(); err != nil {
					t.Fatal(err)
				}
				if n <= 1 || e != nil || samples[2] == 0 {
					t.Fatal(n, e, samples[:4])
				}
			}
			external, e := preview.Open(ctx, path, r.Millis)
			if e != nil {
				t.Fatal(e)
			}
			if e = external.Prime(); e != nil {
				external.Close()
				t.Fatal("no preview", e)
			}
			var probe [256]float32
			n, playErr := external.Read(probe[:])
			external.Close()
			if n < 2 || playErr != nil {
				t.Fatal("preview", n, playErr)
			}
			before, _ := os.ReadFile(path)
			checkEmbeddedFixture(t, r, before)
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

// Local elementary streams from Dolby's AC-4 Online Delivery Kit.
// Exercise normal program discovery instead of invoking a decoder here.
func TestAC4Interop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_AC4_SAMPLES")
	if dir == "" {
		t.Skip("requires LibreMPEG and local AC-4 samples")
	}
	for _, layout := range []string{"2ch_64kbps_", "514ch_192kbps_"} {
		for _, fps := range []string{"25", "2997"} {
			base := "Audio_ID_" + layout + fps + "fps_ac4.ac4"
			t.Run(base, func(t *testing.T) {
				r, err := Read(filepath.Join(dir, base))
				expected := int64(32000)
				if fps == "2997" {
					expected = 32032
				}
				if err != nil || r.Rate != 48000 || r.Millis != expected || !r.ExternalTags() {
					t.Fatal(err, r.Summary)
				}
				d, err := preview.Open(t.Context(), r.Path, r.Millis)
				if err != nil {
					t.Fatal(err)
				}
				defer d.Close()
				if err = d.Prime(); err != nil {
					t.Fatal(err)
				}
				read := func(n int) []float32 {
					got := make([]float32, n)
					for p := 0; p < n; {
						k, e := d.Read(got[p:])
						if e != nil || k < 1 {
							t.Fatal(e, p)
						}
						p += k
					}
					return got
				}
				before := read(48000 * 2)
				var peak float64
				for _, v := range before {
					peak = max(peak, math.Abs(float64(v)))
				}
				if !(peak > 1e-5 && peak < 8) {
					t.Fatal("peak", peak)
				}
				if err = d.SetPosition(24000); err != nil {
					t.Fatal(err)
				}
				at := read(4096)
				t.Log("duration estimate", r.Millis, "peak", peak)
				if !slices.Equal(before[48000:48000+len(at)], at) {
					t.Fatal("seek mismatch")
				}
			})
		}
	}
}
