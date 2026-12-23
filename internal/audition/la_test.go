package audition

import (
	"bytes"
	"encoding/binary"
	"meikotag/internal/decoderpath"
	"meikotag/internal/media"
	"meikotag/internal/preview"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Pairs of original 16-bit stereo WAV and corresponding LA04 files, with
// and without INFO metadata, both sides of the first seek-table boundary.
func TestLAInterop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_LA_SAMPLES")
	if dir == "" {
		t.Skip("requires paired WAV/LA samples, la and ffprobe")
	}
	for _, name := range []string{"tone", "named", "larger", "bigtag"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "中文.la")
			get := func(p string) []byte {
				t.Helper()
				b, e := os.ReadFile(p)
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			src := get(filepath.Join(dir, name+".la"))
			if e := os.WriteFile(path, src, 0600); e != nil {
				t.Fatal(e)
			}
			pcm := func(b []byte) []byte {
				t.Helper()
				n := bytes.Index(b, []byte("data"))
				if n < 0 || n+8 > len(b) || int(binary.LittleEndian.Uint32(b[n+4:])) != len(b)-n-8 {
					t.Fatal("invalid wave data")
				}
				return b[n+8:]
			}
			want := pcm(get(filepath.Join(dir, name+".wav")))
			r, e := media.Read(path)
			if e != nil || r.Millis != int64(len(want))*1000/(44100*4) || r.ExternalTags() {
				t.Fatal(r.Summary, e)
			}
			if name == "named" && r.Title != "Winter" {
				t.Fatal(r.Title)
			}
			check := func() {
				t.Helper()
				d, e := preview.OpenLA(t.Context(), path)
				if e != nil {
					t.Fatal(e)
				}
				defer d.Close()
				if d.Len() != int64(len(want))/4 || d.Channels() != 2 || d.SampleRate() != 44100 {
					t.Fatal("bad wave", d.Len())
				}
				var data [256]float32
				for _, at := range []int64{0, d.Len() - 128} {
					if e = d.SetPosition(at); e != nil {
						t.Fatal(e)
					}
					if n, e := d.Read(data[:]); e != nil || n != len(data) {
						t.Fatal(n, e)
					}
					for i, v := range data {
						if int16(v*32768) != int16(binary.LittleEndian.Uint16(want[int(at)*4+i*2:])) {
							t.Fatal(at, i, v)
						}
					}
				}
			}
			check()
			after, rec, e := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Rain Song"}, "ARTIST": {"夏の夜"}}}, true)
			if e != nil || after.ExternalTags() || after.Title != "Rain Song" || after.Millis != r.Millis {
				t.Fatal(after.Summary, e)
			}
			check()
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.CommandContext(t.Context(), decoderpath.LosslessAudio(), "-cinout")
			cmd.Stdin = f
			cmd.Dir = filepath.Dir(cmd.Path)
			wav, e := cmd.Output()
			f.Close()
			if e != nil || !bytes.Equal(want, pcm(wav)) {
				t.Fatal("decoded PCM changed", e)
			}
			probe := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "format_tags=title", "-of", "default=nokey=1:noprint_wrappers=1", "pipe:0")
			probe.Stdin = bytes.NewReader(wav)
			if title, e := probe.Output(); e != nil || string(bytes.TrimSpace(title)) != "Rain Song" {
				t.Fatal("ffprobe", string(title), e)
			}
			if _, e = media.Restore(rec); e != nil || !bytes.Equal(src, get(path)) {
				t.Fatal("restore", e)
			}
		})
	}
}
