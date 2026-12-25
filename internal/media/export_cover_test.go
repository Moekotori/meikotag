package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCoverExportStaged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cover.png")
	data := cover(t)
	if e := ExportCover(t.Context(), path, data); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, []byte("keep"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if e := ExportCover(ctx, path, data); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(path); e != nil || string(b) != "keep" {
		t.Fatal(e)
	}
	if e := ExportCover(t.Context(), path, data); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(path); e != nil || !bytes.Equal(b, data) {
		t.Fatal(e)
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 1 {
		t.Fatal(entries, e)
	}
}
