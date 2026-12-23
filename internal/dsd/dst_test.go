package dsd

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestDSTFrame(t *testing.T) {
	var decoder dstDecoder
	raw := bytes.Repeat([]byte{0x69, 0x96}, frameBytes)
	out := make([]byte, len(raw))
	frame := append([]byte{0}, raw...)
	if e := decoder.decode(out, frame, 2); e != nil || !bytes.Equal(out, raw) {
		t.Fatalf("plain frame %v", e)
	}
	for _, b := range [][]byte{nil, frame[:20], {0xff, 0x90, 0x08, 0x87}, {0x80, 0}, bytes.Repeat([]byte{255}, 200)} {
		if e := decoder.decode(out, b, 2); e == nil {
			t.Fatal("malformed frame")
		}
	}
}

func TestDSTInterop(t *testing.T) {
	dir := os.Getenv("MEIKOTAG_DST_SAMPLES")
	if dir == "" {
		t.Skip("requires synthetic DSDIFF pairs")
	}
	inputs, e := filepath.Glob(filepath.Join(dir, "*-dst.dff"))
	if e != nil || len(inputs) == 0 {
		t.Fatal(e)
	}
	for _, input := range inputs {
		t.Run(filepath.Base(input), func(t *testing.T) {
			s, e := os.ReadFile(input)
			if e != nil {
				t.Fatal(e)
			}
			raw, e := os.ReadFile(input[:len(input)-8] + ".dff")
			if e != nil {
				t.Fatal(e)
			}
			ch := int(binary.BigEndian.Uint16(raw[bytes.Index(raw, []byte("CHNL"))+12:]))
			n := frameBytes * ch
			i := bytes.LastIndex(raw[:min(len(raw), 512)], []byte("DSD "))
			src := raw[i+12:]
			out := make([]byte, n)
			var decoder dstDecoder
			frames := 0
			for len(src) >= n {
				pos := bytes.Index(s, []byte("DSTF"))
				if pos < 0 {
					t.Fatalf("missing frame %d", frames)
				}
				size := int(binary.BigEndian.Uint64(s[pos+4:]))
				b := s[pos+12 : pos+12+size]
				if e = decoder.decode(out, b, ch); e != nil {
					t.Fatalf("frame %d %x: %v", frames, b[:min(len(b), 8)], e)
				}
				if !bytes.Equal(out, src[:n]) {
					for j, v := range out {
						if v != src[j] {
							t.Fatalf("frame %d byte %d: %x != %x", frames, j, v, src[j])
						}
					}
				}
				s = s[pos+12+size:]
				src = src[n:]
				frames++
			}
			if frames == 0 {
				t.Fatal("no frames")
			}
		})
	}
}
