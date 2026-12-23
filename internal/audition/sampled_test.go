package audition

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/audio"
	"meikotag/internal/media"
	"meikotag/internal/preview"
)

func qoaSample() []byte {
	b := []byte("qoaf")
	be := binary.BigEndian
	b = be.AppendUint32(b, 320)
	b = be.AppendUint32(b, 1<<24|32000)
	b = be.AppendUint16(b, 320)
	b = be.AppendUint16(b, 8+16+16*8)
	b = append(b, make([]byte, 16)...)
	for n := range 16 {
		b = be.AppendUint64(b, uint64(n)<<60|0x00053977a053977a)
	}
	return b
}

func TestBlockPlayback(t *testing.T) {
	vag := make([]byte, 48+16*256)
	copy(vag, "VAGp")
	binary.BigEndian.PutUint32(vag[12:], uint32(len(vag)-48))
	binary.BigEndian.PutUint32(vag[16:], 32000)
	for i := 48; i < len(vag); i += 16 {
		vag[i], vag[i+2] = 12, 0x21
	}
	for _, tc := range []struct {
		format string
		data   []byte
		frames int64
		second float32
	}{{"VAG", vag, 28 * 256, 2}, {"QOA", qoaSample(), 320, 1}} {
		t.Run(tc.format, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			path := filepath.Join(t.TempDir(), "試音."+tc.format)
			if e := os.WriteFile(path, tc.data, 0600); e != nil {
				t.Fatal(e)
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			d, e := openBlocks(ctx, f, tc.format)
			if e != nil {
				t.Fatal(e)
			}
			var a [2]float32
			if n, e := d.Read(a[:]); e != nil || n != 2 || d.SampleRate() != 32000 || d.Len() != tc.frames || a[0]*32768 != 1 || a[1]*32768 != tc.second {
				t.Fatalf("%v %d %v", a, n, e)
			}
			if e := d.SetPosition(d.Len() - 1); e != nil {
				t.Fatal(e)
			}
			if n, e := d.Read(a[:]); n != 1 || !errors.Is(e, io.EOF) {
				t.Fatalf("end %d %v", n, e)
			}
			if e := d.SetPosition(0); e != nil {
				t.Fatal(e)
			}
			if n, e := d.Read(a[:]); n != 2 || e != nil || a[1]*32768 != tc.second {
				t.Fatalf("restart %v %v", a, e)
			}
			cancel()
			if _, e := d.Read(a[:]); !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
		})
	}
}

func TestSampledInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("requires ffmpeg")
	}
	for _, tc := range []struct{ ext, mux, codec, ch string }{
		{"adx", "adx", "adpcm_adx", "2"},
		{"alp", "alp", "adpcm_ima_alp", "2"},
		{"tun", "alp", "adpcm_ima_alp", "1"},
		{"apm", "apm", "adpcm_ima_apm", "2"},
		{"kvag", "kvag", "adpcm_ima_ssi", "2"},
		{"aud", "wsaud", "adpcm_ima_ws", "2"},
		{"ast", "ast", "pcm_s16be_planar", "2"},
		{"voc", "voc", "pcm_u8", "1"},
		{"qoa", "", "", "1"},
		{"wav", "wav", "adpcm_ima_wav", "2"},
		{"bwf", "wav", "adpcm_ms", "2"},
		{"wave", "wav", "adpcm_ms", "1"},
		{"caf", "caf", "adpcm_ima_qt", "2"},
		{"mmf", "mmf", "adpcm_yamaha", "1"},
		{"smaf", "mmf", "adpcm_yamaha", "2"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "試音."+tc.ext)
			if tc.ext == "qoa" {
				if e := os.WriteFile(path, qoaSample(), 0600); e != nil {
					t.Fatal(e)
				}
			} else {
				cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "aevalsrc=0.3*sin(1234*t)|0.2*sin(654*t):sample_rate=22050:duration=0.6", "-ac", tc.ch, "-c:a", tc.codec, "-strict", "experimental", "-f", tc.mux, path)
				if out, e := cmd.CombinedOutput(); e != nil {
					t.Fatalf("%v %s", e, out)
				}
			}
			ref, e := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-i", path, "-f", "s16le", "pipe:1").Output()
			if e != nil {
				t.Fatal(e)
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			var d audio.Decoder
			kind := strings.ToUpper(tc.ext)
			if media.ExtraPCM(kind) {
				d, e = media.OpenPCM(f)
			} else {
				d, e = openBlocks(t.Context(), f, kind)
			}
			if e != nil {
				t.Fatal(e)
			}
			if tc.mux == "wav" {
				// The WAV decoder exposes final block padding. Keep only
				// the original 600 ms, as specified in the fact chunk.
				if d.Len() != 13230 || len(ref) < 13230*d.Channels()*2 {
					t.Fatal("fact", d.Len(), len(ref))
				}
				ref = ref[:13230*d.Channels()*2]
			}
			checkDecodedSamples(t, d, ref)
			if tc.ext == "ast" && os.Getenv("MEIKOTAG_VGMSTREAM_TEST") == "1" {
				game, e := preview.OpenGame(t.Context(), path)
				if e != nil {
					t.Fatal(e)
				}
				defer game.Close()
				checkDecodedSamples(t, game, ref)
			}
		})
	}
}

func checkDecodedSamples(t *testing.T, d audio.Decoder, ref []byte) {
	t.Helper()
	ch := d.Channels()
	if d.Len() <= 0 || int64(len(ref)) < d.Len()*int64(2*ch) || int64(len(ref)) >= (d.Len()+32)*int64(2*ch) {
		t.Fatalf("length %d expected %d frames", d.Len(), len(ref)/(2*ch))
	}
	all := make([]float32, d.Len()*int64(ch))
	for i := 0; i < len(all); {
		n, e := d.Read(all[i:min(len(all), i+678*ch)])
		if n == 0 || e != nil && e != io.EOF {
			t.Fatalf("%v at %d", e, i)
		}
		for j := i; j < i+n; j++ {
			want := int16(binary.LittleEndian.Uint16(ref[j*2:]))
			if all[j]*32768 != float32(want) {
				t.Fatalf("sample %d: %g expected %d", j, all[j]*32768, want)
			}
		}
		i += n
	}
	out := make([]float32, 16*ch)
	for _, at := range []int64{d.Len() - 16, 7, d.Len() / 2, 0} {
		if e := d.SetPosition(at); e != nil {
			t.Fatal(e)
		}
		if n, e := d.Read(out); n != len(out) || e != nil && e != io.EOF || !slices.Equal(out, all[int(at)*ch:int(at)*ch+len(out)]) {
			t.Fatalf("seek to %d: %d %v", at, n, e)
		}
	}
}

func TestVoiceDeltas(t *testing.T) {
	for _, mode := range []byte{1, 2} {
		for _, ch := range []int{1, 2} {
			// VHDR, CHAN and two 8SVX delta planes with different seeds.
			b := make([]byte, 60)
			copy(b, "FORM")
			copy(b[8:], "8SVXVHDR")
			b[19] = 20
			binary.BigEndian.PutUint16(b[32:], 16000)
			b[34], b[35] = 1, mode
			copy(b[40:], "CHAN\x00\x00\x00\x04")
			b[51] = 2
			if ch == 2 {
				b[51] = 6
			}
			copy(b[52:], "BODY")
			for c := range ch {
				b = append(b, 0, byte(3+c*26))
				for i := range 5200 {
					b = append(b, byte(i*7+0xa9+c*31))
				}
			}
			binary.BigEndian.PutUint32(b[4:], uint32(len(b)-8))
			binary.BigEndian.PutUint32(b[56:], uint32(len(b)-60))
			path := filepath.Join(t.TempDir(), "test.8svx")
			if e := os.WriteFile(path, b, 0600); e != nil {
				t.Fatal(e)
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			d, e := openBlocks(t.Context(), f, "8SVX")
			if e != nil {
				t.Fatal(e)
			}
			if d.Channels() != ch || d.Len() != 10400 {
				t.Fatal(d.Len())
			}
			if os.Getenv("MEIKOTAG_INTEROP") == "1" {
				ref, e := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", path, "-f", "s16le", "pipe:1").Output()
				if e != nil {
					t.Fatal(e)
				}
				checkDecodedSamples(t, d, ref)
			} else {
				var first [4]float32
				if n, e := d.Read(first[:]); e != nil || n != 4 || first[0]*128 != 4 {
					t.Fatal(n, e, first)
				}
			}
		}
	}
}
