package echo

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"meikotag/internal/media"
)

func TestDesktopEditorRegistration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "乐库 #1 & 100%")
	t.Setenv("HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	name := "MeikoTag"
	switch runtime.GOOS {
	case "darwin":
		dir = filepath.Join(dir, "Library", "Application Support")
	case "linux":
		name = "meikotag"
		t.Setenv("XDG_DATA_HOME", "relative")
		if dataRoot() != filepath.Join(dir, ".local", "share") {
			t.Fatal("unsafe relative data root", dataRoot())
		}
		t.Setenv("XDG_DATA_HOME", dir)
	case "windows":
		name += ".exe"
	default:
		t.Skip("desktop only")
	}
	file := filepath.Join(dir, "MeikoTag", "echo.path")
	for _, bad := range []string{name, filepath.Join(dir, "other"), filepath.Join(dir, "bad\n", name)} {
		registerEditor(bad)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("unexpected registration", err)
	}
	for _, folder := range []string{"portable", "portable", "new"} {
		exe := filepath.Join(dir, folder, name)
		registerEditor(exe)
		data, err := os.ReadFile(file)
		if err != nil || string(data) != "v1\n"+exe {
			t.Fatal(string(data), err)
		}
	}
	j := NewSaveJournal()
	if j == nil || j.path != filepath.Join(dir, "MeikoTag", "echo-saves-v1.sqlite") {
		t.Fatal("inconsistent journal directory", j)
	}
	defer j.Close()
	if err := j.Record(filepath.Join(dir, "song.wav"), media.Stamp{Size: 1}, media.Stamp{Size: 2}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(j.path); err != nil {
		t.Fatal(err)
	}
}

// Compare a verified replacement with backup and the same operation plus
// a warm journal. No user data, external decoder or running ECHO is needed.
func BenchmarkEchoSave(b *testing.B) {
	for _, mode := range []string{"WithoutJournal", "WithJournal"} {
		b.Run(mode, func(b *testing.B) {
			dir := b.TempDir()
			path := filepath.Join(dir, "audio.wav")
			data := make([]byte, 44+4<<20)
			copy(data, "RIFF....WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data")
			binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
			binary.LittleEndian.PutUint32(data[40:], uint32(len(data)-44))
			if err := os.WriteFile(path, data, 0600); err != nil {
				b.Fatal(err)
			}
			record, err := media.Read(path)
			if err != nil {
				b.Fatal(err)
			}
			var j *SaveJournal
			if mode == "WithJournal" {
				j = &SaveJournal{path: filepath.Join(dir, "journal.sqlite")}
				if err := j.open(); err != nil {
					b.Fatal(err)
				}
				defer j.Close()
			}
			patches := [...]media.Patch{{Tags: media.Tags{"TITLE": {"One"}}}, {Tags: media.Tags{"TITLE": {"Two"}}}}
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				before := record.Stamp
				record, _, err = media.Save(b.Context(), record, patches[i], true)
				if err != nil {
					b.Fatal(err)
				}
				if err := j.Record(path, before, record.Stamp, false); err != nil {
					b.Fatal(err)
				}
				i ^= 1
			}
		})
	}
}
