package media

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Independent demuxers should see standard tags and decode exactly the same
// number and value of samples. Use tiny local tones and a synthetic Sony PCM.
func TestEmbeddedInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("requires ffmpeg and ffprobe")
	}
	for _, tc := range []struct{ ext, codec, field string }{
		{"au", "pcm_s24be", "TITLE"}, {"snd", "pcm_mulaw", "TITLE"}, {"sox", "pcm_s32le", "COMMENT"},
		{"voc", "pcm_u8", "COMMENT"}, {"rm", "real_144", "TITLE"}, {"oma", "", "TITLE"},
		{"ircam", "pcm_s16le", "COMMENT"}, {"mmf", "adpcm_yamaha", "TITLE"}, {"dtshd", "dca", "COMMENT"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tone."+tc.ext)
			if tc.ext == "dtshd" {
				packets, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=0.14", "-ac", "2", "-c:a", tc.codec, "-strict", "-2", "-f", "dts", "pipe:1").Output()
				if e != nil {
					t.Fatal(e)
				}
				b := portableFixture(t, "dtshd")[:48]
				be.PutUint64(b[40:], uint64(len(packets)))
				if e = os.WriteFile(path, append(b, packets...), 0600); e != nil {
					t.Fatal(e)
				}
			} else if tc.ext == "oma" {
				b := portableFixture(t, "oma")
				for i := 96; i < len(b); i++ {
					b[i] = byte(i)
				}
				if e := os.WriteFile(path, b, 0600); e != nil {
					t.Fatal(e)
				}
			} else {
				mux := tc.ext
				if mux == "snd" {
					mux = "au"
				}
				out, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "sine=sample_rate=8000:duration=0.14", "-c:a", tc.codec, "-metadata", "title=Example", "-f", mux, path).CombinedOutput()
				if e != nil {
					t.Fatal(e, string(out))
				}
			}
			pcm := func() []byte {
				out, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-i", path, "-map", "0:a:0", "-f", "s32le", "pipe:1").Output()
				if e != nil || len(out) < 512 {
					t.Fatal("decode", e, len(out))
				}
				return out
			}
			before := pcm()
			r, e := Read(path)
			if e != nil {
				t.Fatal(e)
			}
			const value = "Ocean 01"
			after, rec, e := Save(t.Context(), r, Patch{Tags: Tags{tc.field: {value}}}, true)
			if e != nil || after.ExternalTags() {
				t.Fatal(e, after.Summary)
			}
			if !bytes.Equal(before, pcm()) {
				t.Fatal("changed decoded samples")
			}
			if tc.ext != "voc" && tc.ext != "mmf" && tc.ext != "ircam" {
				key := strings.ToLower(tc.field)
				if tc.ext == "dtshd" {
					key = "fileinfo"
				}
				out, e := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "format_tags="+key, "-of", "default=nw=1:nk=1", path).Output()
				if e != nil || strings.TrimSpace(string(out)) != value {
					t.Errorf("ffprobe: %v %q", e, out)
				}
			}
			if _, e = Restore(rec); e != nil {
				t.Fatal(e)
			}
		})
	}
}

// Short public codec samples from https://samples.ffmpeg.org/real-audio/.
// Opt-in and local only. Never modify the reference files.
func TestRealAudioInterop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_RA_SAMPLES")
	if dir == "" {
		t.Skip("requires local RealAudio v3/v4 samples")
	}
	for _, name := range []string{"ra3.ra", "ra4-28_8.ra"} {
		data, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		path := fixture(t, "ra", data)
		decode := func() []byte {
			pcm, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", path, "-f", "s16le", "pipe:1").Output()
			if e != nil || len(pcm) == 0 {
				t.Fatal(e)
			}
			return pcm
		}
		before := decode()
		r, e := Read(path)
		if e != nil {
			t.Fatal(e)
		}
		p := Patch{Tags: Tags{"TITLE": {"Autumn"}, "ARTIST": {"Meiko"}, "COMMENT": {"hello"}, "COPYRIGHT": {"test"}}}
		after, rec, e := Save(t.Context(), r, p, true)
		if e != nil || after.ExternalTags() || !bytes.Equal(before, decode()) {
			t.Fatal(name, e, after.Summary)
		}
		got, e := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "format_tags=title", "-of", "default=nw=1:nk=1", path).Output()
		if e != nil || strings.TrimSpace(string(got)) != "Autumn" {
			t.Fatal(e, string(got))
		}
		if _, e = Restore(rec); e != nil {
			t.Fatal(e)
		}
	}
}
