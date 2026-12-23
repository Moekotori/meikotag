package audition

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"meikotag/internal/media"
	"meikotag/internal/preview"
)

// Generate tones from scratch. No commercial music, ROM or library files.
func qsfTone() []byte {
	var code []byte
	// Allow the DSP to settle, then configure a looping square wave.
	code = append(code, 0xf3, 0x06, 0, 0x10, 0xfe)
	for _, pair := range [][2]byte{{1, 0}, {4, 64}, {5, 64}, {2, 0x10}, {6, 0x18}} {
		hi, lo := byte(0), pair[1]
		if pair[0] == 2 || pair[0] == 6 {
			hi, lo = lo, 0
		}
		for i, x := range []byte{hi, lo, pair[0]} {
			code = append(code, 0x3e, x, 0x32, byte(i), 0xd0)
		}
		code = append(code, 0x06, 0, 0x10, 0xfe)
	}
	code = append(code, 0x18, 0xfe)
	code = append(code, make([]byte, 0x8000-len(code))...)
	pcm := make([]byte, 65536)
	for i := range pcm {
		pcm[i] = 0x40
		if i%64 < 32 {
			pcm[i] = 0xc0
		}
	}
	var b []byte
	for i, m := range [][]byte{code, pcm} {
		b = append(b, []string{"Z80", "SMP"}[i]...)
		b = binary.LittleEndian.AppendUint32(b, 0)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(m)))
		b = append(b, m...)
	}
	return b
}

func snsfTone() []byte {
	// A tiny SPC700 program at $0200: configure voice 0, direct gain, a
	// looping BRR block, then idle. Source directory entry at $0280.
	var spc []byte
	for _, pair := range [][2]byte{{0x6c, 0x20}, {0x0c, 0x60}, {0x1c, 0x60}, {0x5d, 2}, {0x00, 0x60}, {0x01, 0x60}, {0x02, 0}, {0x03, 4}, {0x04, 32}, {0x05, 0}, {0x07, 0x70}, {0x5c, 0}, {0x4c, 1}} {
		spc = append(spc, 0x8f, pair[0], 0xf2, 0x8f, pair[1], 0xf3)
	}
	spc = append(spc, 0x2f, 0xfe)
	spc = append(spc, make([]byte, 128-len(spc))...)
	spc = append(spc, 0x84, 2, 0x84, 2, 0xa3, 0x66, 0x66, 0x66, 0x66, 0xaa, 0xaa, 0xaa, 0xaa)
	// Host code uploads the program via the standard four APU ports.
	var host []byte
	put := func(i, x byte) { host = append(host, 0xa9, x, 0x8d, 0x40+i, 0x21) }
	wait := func(x byte) { host = append(host, 0xad, 0x40, 0x21, 0xc9, x, 0xd0, 0xf9) }
	wait(0xaa)
	put(2, 0)
	put(3, 2)
	put(1, 1)
	put(0, 0xcc)
	wait(0xcc)
	for i, x := range spc {
		put(1, x)
		put(0, byte(i))
		wait(byte(i))
	}
	put(2, 0)
	put(3, 2)
	put(1, 0)
	put(0, byte(len(spc)+1))
	host = append(host, 0x80, 0xfe)
	image := make([]byte, 0x8000)
	copy(image, host)
	copy(image[0x7fc0:], "MEIKO TEST TONE      ")
	image[0x7fd5] = 0x20
	image[0x7fd7] = 5
	image[0x7fd9] = 1
	image[0x7fdc], image[0x7fdd] = 0xff, 0xff
	image[0x7ffd] = 0x80
	return append([]byte{0, 0, 0, 0, 0, 0x80, 0, 0}, image...)
}

func TestConsoleInterop(t *testing.T) {
	if os.Getenv("MEIKOTAG_CONSOLE_TEST") != "1" {
		t.Skip("requires both console helpers")
	}
	for _, tc := range []struct {
		ext  string
		ver  byte
		rate int
		body func() []byte
	}{{"qsf", 0x41, 24038, qsfTone}, {"snsf", 0x23, 32000, snsfTone}} {
		t.Run(tc.ext, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name string, program []byte, lib string) string {
				t.Helper()
				var z bytes.Buffer
				if len(program) > 0 {
					zw := zlib.NewWriter(&z)
					if _, e := zw.Write(program); e != nil {
						t.Fatal(e)
					}
					if e := zw.Close(); e != nil {
						t.Fatal(e)
					}
				}
				b := []byte{'P', 'S', 'F', tc.ver, 0, 0, 0, 0}
				b = binary.LittleEndian.AppendUint32(b, uint32(z.Len()))
				b = binary.LittleEndian.AppendUint32(b, crc32.ChecksumIEEE(z.Bytes()))
				b = append(b, z.Bytes()...)
				b = append(b, "[TAG]length=0:00.450\nfade=0.050\n"...)
				if lib != "" {
					b = append(b, "_lib="+lib+"\n"...)
				}
				path := filepath.Join(dir, name)
				if e := os.WriteFile(path, b, 0600); e != nil {
					t.Fatal(e)
				}
				return path
			}
			play := func(path string) []float32 {
				t.Helper()
				r, e := media.Read(path)
				if e != nil || r.Millis != 500 {
					t.Fatal(r.Summary, e)
				}
				r, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"音源"}}}, false)
				if e != nil || r.Title != "音源" || r.ExternalTags() {
					t.Fatal(r.Summary, e)
				}
				d, e := preview.OpenConsole(t.Context(), r.Format, r.Millis, r.StageChip)
				if e != nil {
					t.Fatal(e)
				}
				defer d.Close()
				if d.SampleRate() != tc.rate || d.Channels() != 2 || d.Len() != int64(tc.rate/2) {
					t.Fatal(d.SampleRate(), d.Len())
				}
				out := make([]float32, d.Len()*2)
				for i := 0; i < len(out); {
					n, e := d.Read(out[i:])
					if n <= 0 || e != nil {
						t.Fatal("read", n, e)
					}
					i += n
				}
				if slices.Max(out) < 0.001 || slices.Min(out) > -0.001 {
					t.Fatalf("silent signal %g..%g", slices.Min(out), slices.Max(out))
				}
				if e = d.SetPosition(3717); e != nil {
					t.Fatal(e)
				}
				var after [512]float32
				if n, e := d.Read(after[:]); e != nil || n != len(after) || !slices.Equal(out[7434:7434+len(after)], after[:]) {
					t.Fatal("seek", n, e)
				}
				return out
			}
			body := tc.body()
			full := play(write("原始."+tc.ext, body, ""))
			lib := "伴奏." + tc.ext + "lib"
			write(lib, body, "")
			mini := play(write("乐曲.mini"+tc.ext, nil, lib))
			if !slices.Equal(full, mini) {
				t.Fatal("library rendering differs")
			}
		})
	}
}
