package audition

import (
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"meikotag/internal/media"
)

func TestPreviewSamples(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 to generate audio")
	}
	for _, tc := range []struct{ ext, mux, codec, ch string }{
		{"caf", "caf", "pcm_s24be", "2"}, {"caf", "caf", "pcm_f32le", "1"}, {"wav", "wav", "pcm_alaw", "1"}, {"w64", "w64", "pcm_s16le", "2"},
		{"oga", "ogg", "flac", "2"}, {"opus", "opus", "libopus", "2"}, {"ogg", "ogg", "libopus", "1"},
		{"mka", "matroska", "flac", "2"}, {"webm", "webm", "libopus", "2"}, {"weba", "webm", "libopus", "1"}, {"mka", "matroska", "aac", "2"},
	} {
		t.Run(tc.ext+"-"+tc.codec, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "试听."+tc.ext)
			if out, e := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "sine=frequency=440:duration=2.4:sample_rate=48000", "-ac", tc.ch, "-c:a", tc.codec, "-f", tc.mux, path).CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
			r, err := media.Read(path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var d audio.Decoder
			if media.IsPacketOgg(f) {
				d, err = openOgg(f)
			} else if tc.mux == "matroska" || tc.mux == "webm" {
				d, err = openMatroska(f)
			} else {
				d, err = media.OpenPCM(f)
			}
			if err != nil {
				t.Fatal(err)
			}
			frames := 115200
			if tc.codec == "aac" {
				frames = (1 + (frames+1023)/1024) * 1024
			}
			if int(d.Len()) != frames || d.SampleRate() != 48000 {
				t.Fatal(d.Len(), d.SampleRate())
			}
			buf := make([]float32, d.Channels()*1733)
			var all []float32
			for {
				n, e := d.Read(buf)
				all = append(all, buf[:n]...)
				if e == io.EOF {
					break
				}
				if e != nil || n <= 0 || len(all) > frames*d.Channels() {
					t.Fatal(n, e)
				}
			}
			if len(all) != frames*d.Channels() {
				t.Fatal(len(all))
			}
			for _, pos := range []int64{109000, 333, 115198, 0} {
				if e := d.SetPosition(pos); e != nil {
					t.Fatal(e)
				}
				n, e := d.Read(buf)
				if e != nil || n != min(len(buf), len(all)-int(pos)*d.Channels()) {
					t.Fatal(n, e)
				}
				var diff, power float64
				for i, v := range buf[:n] {
					diff += math.Abs(float64(v - all[int(pos)*d.Channels()+i]))
					power += math.Abs(float64(v))
				}
				if math.IsNaN(power) || power/float64(n) < 0.001 || diff/float64(n) > 0.012 {
					t.Fatalf("seek %d mean level %f difference %f", pos, power/float64(n), diff/float64(n))
				}
			}
			player, err := Open(path, r.Format)
			if err != nil {
				t.Fatal(err)
			}
			defer player.Close()
			if player.Duration() != time.Duration(frames)*time.Second/48000 {
				t.Fatal(player.Duration())
			}
		})
	}
}

// The leading ID3 and MP4 metadata written on save must not confuse
// format sniffing. Opening the player paused does not use a sound device.
func TestTaggedPreviews(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 to generate audio")
	}
	for _, tc := range []struct{ ext, mux, codec string }{
		{"aac", "adts", "aac"}, {"adts", "adts", "aac"}, {"3ga", "3gp", "aac"}, {"3gp", "3gp", "aac"}, {"3g2", "3g2", "aac"},
		{"alac", "ipod", "alac"}, {"m4r", "ipod", "aac"}, {"mp4a", "mp4", "aac"}, {"vorbis", "ogg", "libvorbis"}, {"opus", "ogg", "libopus"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "标签."+tc.ext)
			if out, e := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i", "sine=frequency=325:duration=0.32", "-c:a", tc.codec, "-f", tc.mux, path).CombinedOutput(); e != nil {
				t.Fatal(e, string(out))
			}
			r, e := media.Read(path)
			if e != nil {
				t.Fatal(e)
			}
			r, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"行星"}, "LYRICS": {"[00:00.010]星"}}}, false)
			if e != nil {
				t.Fatal(e)
			}
			player, e := Open(path, r.Format)
			if e != nil {
				t.Fatal(e)
			}
			defer player.Close()
			if ms := player.Duration().Milliseconds(); ms < 300 || ms > 380 {
				t.Fatalf("duration = %d", ms)
			}
			player.Seek(150 * time.Millisecond)
			if err := player.Err(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
