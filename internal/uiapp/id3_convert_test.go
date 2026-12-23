package uiapp

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/media"
)

func TestID3ConversionConfirmation(t *testing.T) {
	// Inert MPEG frames exercise the file/receipt path without any playback.
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	path := filepath.Join(t.TempDir(), "test.mp3")
	if err := os.WriteFile(path, bytes.Repeat(frame, 24), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{
		"TITLE": {"Track"}, "DATE": {"2021-03-29"}, "ARTIST": {"A", "B"}, "ARRANGER": {"C"},
	}}, false)
	if err != nil || r.ID3Version() != 4 {
		t.Fatal(r.ID3Version(), err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Resize(990, 640)
	a.c.Post(func() { a.backup.Set(false) })
	tt.Advance(time.Second)
	clickControl(t, tt, "文件")
	tt.Advance(time.Second)
	clickControl(t, tt, "检查兼容性并转换到 ID3v2.3")
	eventually(t, tt, func() bool { return a.prompt.Peek() != nil && !a.writing.Peek() })
	if !textSeen(tt, "ARTIST") || !textSeen(tt, "2021-03-29") {
		t.Fatal(tt.Texts())
	}
	if file, err := os.ReadFile(path); err != nil || !bytes.Equal(file, before) {
		t.Fatal("preflight changed file", err)
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "备份并转换")
	eventually(t, tt, func() bool {
		e := a.current.Peek()
		return !a.writing.Peek() && e != nil && e.record.ID3Version() == 3 && e.receipt.Backup != ""
	})
	e := a.current.Peek()
	bak, err := os.ReadFile(e.receipt.Backup)
	if err != nil || !bytes.Equal(before, bak) || e.record.Tags.First("DATE") != "2021-03-29" || len(e.record.Tags["ARTIST"]) != 2 {
		t.Fatal(err, e.record.Tags)
	}
	a.c.Post(func() { a.undo(e.record.ID, e.receipt) })
	eventually(t, tt, func() bool { e := a.current.Peek(); return !a.writing.Peek() && e != nil && e.record.ID3Version() == 4 })
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(before, data) {
		t.Fatal("restore", err)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked %.300s", issues)
	}
}
