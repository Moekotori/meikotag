package media

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSaveWhilePlaying(t *testing.T) {
	for _, tc := range []struct {
		name  string
		share uint32
		allow bool
	}{
		{"playing", windows.FILE_SHARE_READ | windows.FILE_SHARE_DELETE, true},
		{"long", windows.FILE_SHARE_READ | windows.FILE_SHARE_DELETE, true},
		{"writer", windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE, false},
		{"locked", windows.FILE_SHARE_READ, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.name == "long" {
				dir = filepath.Join(dir, strings.Repeat("A", 144), strings.Repeat("B", 132))
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, "音乐 🎧.wav")
			original := waveFixture("RIFF")
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			openReader := func() *os.File {
				access := uint32(windows.GENERIC_READ)
				if tc.name == "writer" {
					access |= windows.GENERIC_WRITE
				}
				winPath, err := mediaWinPath(path)
				if err != nil {
					t.Fatal(err)
				}
				h, err := windows.CreateFile(windows.StringToUTF16Ptr(winPath), access, tc.share, nil, windows.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				f := os.NewFile(uintptr(h), path)
				t.Cleanup(func() { f.Close() })
				return f
			}
			reader := openReader()
			prefix := make([]byte, 51)
			if _, err := io.ReadFull(reader, prefix); err != nil {
				t.Fatal(err)
			}
			old, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			saved, receipt, err := Save(t.Context(), old, Patch{Tags: Tags{"TITLE": {"新标题"}, "LYRICS": {"[00:00.00]新歌词"}}}, true)
			if (err == nil) != tc.allow {
				t.Fatalf("save: %v", err)
			}
			rest, e := io.ReadAll(reader)
			if e != nil || !bytes.Equal(append(prefix, rest...), original) {
				t.Fatal("active reader changed", e)
			}
			if tc.allow {
				current, e := Read(path)
				if e != nil || current.Title != "新标题" {
					t.Fatal("new title", e)
				}
				if saved.FileKey != current.FileKey || saved.Stamp != current.Stamp || saved.Revision != current.Revision {
					t.Fatalf("published file identity differs from save result: saved=%x current=%x", saved.FileKey, current.FileKey)
				}
				second := openReader()
				if _, e = Restore(receipt); e != nil {
					t.Fatal("undo", e)
				}
				if info, e := second.Stat(); e != nil || info.Size() != current.Size {
					t.Fatal("undo displaced reader", e)
				}
			}
			if data, e := os.ReadFile(path); e != nil || !bytes.Equal(data, original) {
				t.Fatal("original not preserved", e)
			}
		})
	}
}
