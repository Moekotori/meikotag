package audition

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"meikotag/internal/media"
	"meikotag/internal/preview"
)

func TestFrogInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_OFR_TEST") != "1" {
		t.Skip("requires ofr and ffmpeg")
	}
	for _, bit := range []string{"16", "24"} {
		t.Run(bit, func(t *testing.T) {
			dir := t.TempDir()
			wav := filepath.Join(dir, "source.wav")
			encoded := filepath.Join(dir, "音乐.ofr")
			if out, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=sample_rate=44100:duration=0.2", "-ac", "2", "-c:a", "pcm_s"+bit+"le", wav).CombinedOutput(); e != nil {
				t.Fatalf("%v %s", e, out)
			}
			if out, e := exec.CommandContext(t.Context(), "ofr", "--encode", "--silent", wav, "--output", encoded).CombinedOutput(); e != nil {
				t.Fatalf("%v %s", e, out)
			}
			raw, e := os.ReadFile(encoded)
			if e != nil {
				t.Fatal(e)
			}
			r, e := media.Read(encoded)
			if e != nil || strconv.Itoa(r.Bits) != bit {
				t.Fatal(r.Summary, e)
			}
			after, rec, e := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"夜空"}, "ARTIST": {"Rain"}}}, true)
			if e != nil || after.ExternalTags() || after.Title != "夜空" {
				t.Fatal(after.Summary, e)
			}
			ref, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", wav, "-f", "s32le", "pipe:1").Output()
			if e != nil {
				t.Fatal(e)
			}
			d, e := preview.OpenFrog(t.Context(), encoded)
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
			all := make([]float32, d.Len()*2)
			for at := 0; at < len(all); {
				n, e := d.Read(all[at:])
				if n == 0 || e != nil && e != io.EOF {
					t.Fatalf("read %d %v", n, e)
				}
				at += n
			}
			if len(all)*4 != len(ref) {
				t.Fatal("size", len(all), len(ref))
			}
			for i, v := range all {
				if int32(v*2147483648) != int32(binary.LittleEndian.Uint32(ref[i*4:])) {
					t.Fatal("sample", i)
				}
			}
			if e = d.SetPosition(183); e != nil {
				t.Fatal(e)
			}
			var out [80]float32
			if n, e := d.Read(out[:]); n != len(out) || e != nil || !slices.Equal(out[:], all[366:446]) {
				t.Fatalf("seek %d %v", n, e)
			}
			d.Close()
			if _, e = media.Restore(rec); e != nil {
				t.Fatal(e)
			}
			if current, e := os.ReadFile(encoded); e != nil || !bytes.Equal(current, raw) {
				t.Fatal("restore", e)
			}
		})
	}
}
