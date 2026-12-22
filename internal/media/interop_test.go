package media

import (
	"bytes"
	"context"
	"meikotag/internal/preview"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Optional independent decoding checks for the extra formats.
func TestMoreAudioFormats(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 with ffmpeg available")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, tc := range []struct{ ext, codec, mux string }{
		{"caf", "pcm_s16le", "caf"}, {"alac", "alac", "ipod"}, {"m4r", "aac", "ipod"}, {"mp4a", "aac", "mp4"},
		{"mpa", "mp2", "mp2"}, {"mpga", "libmp3lame", "mp3"}, {"adts", "aac", "adts"}, {"vorbis", "libvorbis", "ogg"},
		{"3ga", "aac", "3gp"}, {"3gp", "aac", "3gp"}, {"3g2", "aac", "3g2"},
		{"mp2", "mp2", "mp2"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "demo."+tc.ext)
			ff := func(args ...string) []byte {
				t.Helper()
				b, err := exec.CommandContext(ctx, "ffmpeg", append([]string{"-loglevel", "error", "-nostdin"}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("%v %s", err, b)
				}
				return b
			}
			ff("-f", "lavfi", "-i", "sine=duration=0.15", "-c:a", tc.codec, "-f", tc.mux, path)
			decode := func() []byte { return ff("-i", path, "-map", "0:a:0", "-c:a", "pcm_s32le", "-f", "s32le", "-") }
			before := decode()
			r, err := Read(path)
			if err != nil || r.Rate != 44100 || r.Millis < 140 || r.Millis > 230 {
				t.Fatal(err, r.Summary)
			}
			patch := Patch{Tags: Tags{"TITLE": {"春风"}, "LYRICS": {"[00:00.01]雨"}, "LYRICS:TRANSLATION": {"rain"}}}
			if tc.codec == "mp2" || tc.ext == "adts" {
				if !r.SupportsSYLT() {
					t.Fatal("no native SYLT", tc.ext)
				}
				patch.Tags["SYLT:und:"] = []string{"[00:00,020]雨"}
			}
			if strings.HasPrefix(tc.ext, "3g") {
				patch.ChangeCover = true
				patch.Cover = cover(t)
			}
			r, rec, err := Save(ctx, r, patch, true)
			if err != nil || !r.HasLyrics || r.Title != "春风" || !bytes.Equal(r.Cover, patch.Cover) {
				t.Fatal(err, r.Summary)
			}
			if len(before) == 0 || !bytes.Equal(before, decode()) {
				t.Fatal("audio changed")
			}
			if orig, err := Restore(rec); err != nil || orig.Revision != rec.BeforeRevision {
				t.Fatalf("restore %s: %v", tc.ext, err)
			}
		})
	}
}

// Optional interoperability smoke with the same executable as the fallback player.
func TestExternalAudioRoundTrip(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 with ffmpeg available")
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	ff := func(t *testing.T, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-loglevel", "error", "-nostdin"}, args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v %v %s", args, err, stderr.String())
		}
		return out
	}
	for _, tc := range []struct {
		ext, codec string
		raw        []byte
	}{
		{"m4a", "aac", nil}, {"m4a", "alac", nil}, {"wma", "wmav2", nil},
		{"aiff", "pcm_s16be", nil}, {"ogg", "libvorbis", nil}, {"oga", "flac", nil},
		{"dsf", "DSF", dsfFixture()}, {"dff", "DFF", dffFixture(false)},
	} {
		t.Run(tc.codec, func(t *testing.T) {
			var path string
			if tc.raw != nil {
				path = fixture(t, tc.ext, tc.raw)
			} else {
				path = filepath.Join(t.TempDir(), "sample."+tc.ext)
				ff(t, "-f", "lavfi", "-i", "sine=frequency=453:duration=0.28", "-c:a", tc.codec, path)
			}
			decode := func() []byte { return ff(t, "-i", path, "-map", "0:a:0", "-c:a", "pcm_s32le", "-f", "s32le", "-") }
			before := decode()
			if len(before) == 0 {
				t.Fatal("empty audio")
			}
			r, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			multi := []string{"one", "二", "3"}
			translation := strings.Repeat("[00:01.001]春\n", 3100)
			p := Patch{Tags: Tags{"LYRICS": {"[00:00.010]月"}, "LYRICS:TRANSLATION": {translation}, "LYRICS:ROMANIZATION": {"tsuki"}, "ARTIST": multi, "GENRE": multi}, ChangeCover: true, Cover: cover(t)}
			r, _, err = Save(ctx, r, p, true)
			if err != nil || !slices.Equal(r.Tags["ARTIST"], multi) || !slices.Equal(r.Tags["GENRE"], multi) || r.Tags.First("LYRICS:TRANSLATION") != translation {
				t.Fatal(err, r.Tags.First("ARTIST"))
			}
			r, receipt, err := Save(ctx, r, Patch{Tags: Tags{"TITLE": {"New"}, "LYRICS:TRANSLATION": nil}, ChangeCover: true}, true)
			if err != nil || r.Tags.First("LYRICS:TRANSLATION") != "" || r.HasCover || r.Tags.First("LYRICS:ROMANIZATION") != "tsuki" {
				t.Fatal(err)
			}
			if tc.ext == "dsf" || tc.ext == "dff" {
				d, err := preview.Open(ctx, path, r.Millis)
				if err != nil {
					t.Fatal(err)
				}
				defer d.Close()
				buf := make([]float32, 64)
				if n, e := d.Read(buf); n <= 0 {
					t.Fatal(n, e)
				}
				if e := d.SetPosition(0); e != nil {
					t.Fatal(e)
				}
				if n, e := d.Read(buf); n <= 0 {
					t.Fatal(n, e)
				}
				if err := d.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if !bytes.Equal(before, decode()) { // also verifies the stream after seeking
				t.Fatal("decoded audio changed")
			}
			r, err = Restore(receipt)
			if err != nil || r.Revision != receipt.BeforeRevision || !r.HasCover || r.Tags.First("LYRICS:TRANSLATION") != translation {
				t.Fatalf("restore %s: %v", tc.ext, err)
			}
		})
	}
}
