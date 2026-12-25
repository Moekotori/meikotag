package lyrics

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDesktopExportTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "春 #1.lrc")
	raw := strings.Repeat("[00:01.00]歌词🌇\n", 3000)
	if err := ExportContext(t.Context(), path, raw); err != nil {
		t.Fatal(err)
	}
	if v, e := os.ReadFile(path); e != nil || string(v) != raw {
		t.Fatal("long text changed", e)
	}
	if err := ExportContext(t.Context(), path, "edited"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ExportContext(ctx, path, "canceled"); !errors.Is(err, context.Canceled) {
		t.Fatal("uncancellable", err)
	}
	previous, err := os.Lstat(path)
	if err != nil || !os.SameFile(previous, previous) {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "staged")
	if err = os.WriteFile(tmp, []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = publishLyric(tmp, path, nil); err == nil {
		t.Fatal("new destination overwritten")
	}
	if err = os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("newest"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, previous.ModTime(), previous.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err = publishLyric(tmp, path, previous); !errors.Is(err, errExportChanged) {
		t.Fatal("replaced destination overwritten", err)
	}
	if v, e := os.ReadFile(path); e != nil || string(v) != "newest" {
		t.Fatal("lost new destination", e)
	}
	if v, e := os.ReadFile(path + ".old"); e != nil || string(v) != "edited" {
		t.Fatal("lost previous destination", e)
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(path, 0400); err != nil {
			t.Fatal(err)
		}
		if err = Export(path, "x"); err == nil {
			t.Fatal("read-only file replaced")
		}
		link := filepath.Join(dir, "link.lrc")
		if err = os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if err = Export(link, "x"); err == nil {
			t.Fatal("symlink replaced")
		}
	}
}
