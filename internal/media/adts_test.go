package media

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestADTSTimeAndHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "var.adts")
	frame := func(size, blocks int) []byte {
		// AAC-LC, 48000 Hz, stereo.
		h := []byte{255, 241, 0x4c, 0x80 | byte(size>>11), byte(size >> 3), byte(size<<5) | 31, 0xfc | byte(blocks-1)}
		return append(h, make([]byte, size-7)...)
	}
	body := bytes.Repeat(append(frame(180, 1), frame(300, 2)...), 50)
	body = append(body, append([]byte("TAG"), make([]byte, 125)...)...)
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Read(path)
	if err != nil || r.Millis != 3200 || r.Channels != 2 || r.Kbps != 60 || r.Rate != 48000 {
		t.Fatal(err, r.Summary, r.Channels)
	}
	r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"LYRICS": {string(bytes.Repeat([]byte("la "), 5000))}}}, false)
	if err != nil || r.Millis != 3200 || r.Kbps != 60 {
		t.Fatal(err, r.Summary)
	}
	if p, e := Probe(path); e != nil || p.Millis != 3200 || p.Kbps != 60 {
		t.Fatal(e, p)
	}
	for _, bad := range [][]byte{frame(80, 1)[:19], append(frame(40, 1), frame(18, 1)[:11]...), {255, 241, 60, 128, 1, 255, 252, 0, 0, 0, 0, 0, 0, 0, 0}} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil {
			t.Fatal("bad header accepted")
		}
	}
}
