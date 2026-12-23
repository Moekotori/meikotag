package media

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestRejectInvalidMPEG(t *testing.T) {
	for name, data := range map[string][]byte{
		"text":      []byte("not an audio file\n"),
		"truncated": mp3Fixture(417)[:160],
		"badSync":   append(mp3Fixture(417), make([]byte, 640)...),
		"tagsOnly":  append([]byte("ID3\x04\x00\x00\x00\x00\x00\x10"), make([]byte, 16)...),
		"noAudio":   bytes.Repeat([]byte("plain text "), 512),
		"wave":      waveFixture("RIFF"),
		"renamed":   append([]byte("fLaC"), mp3Fixture(32768)...),
	} {
		t.Run(name, func(t *testing.T) {
			path := fixture(t, "mp3", data)
			if _, err := Probe(path); !errors.Is(err, ErrInvalidAudio) {
				t.Fatalf("probe: %v", err)
			}
			if _, _, err := InspectFields(path); !errors.Is(err, ErrInvalidAudio) {
				t.Fatalf("fields: %v", err)
			}
			r, err := Read(path)
			if !errors.Is(err, ErrInvalidAudio) {
				t.Fatalf("read: %v", err)
			}
			r.Revision = "old-index"
			if _, _, err = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"test"}}}, true); !errors.Is(err, ErrInvalidAudio) {
				t.Fatalf("save: %v", err)
			}
			if b, err := os.ReadFile(path); err != nil || !bytes.Equal(data, b) {
				t.Fatal("file changed", err)
			}
			if _, err := os.Stat(backupPath(path)); !os.IsNotExist(err) {
				t.Fatal("unexpected backup", err)
			}
		})
	}
}
