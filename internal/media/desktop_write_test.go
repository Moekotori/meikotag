//go:build linux || darwin

package media

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"meikotag/internal/filemove"
)

func TestDesktopCopyBackup(t *testing.T) {
	data := waveFixture("RIFF")
	src := fixture(t, "wav", data)
	if err := os.Chmod(src, 0640); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(filepath.Dir(src), "undo")
	before, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	if err = copyBackup(t.Context(), src, dst, before.Size()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(dst)
	if err != nil || os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("backup metadata", err)
	}
	if err = os.WriteFile(src, bytes.Repeat([]byte{0}, len(data)), 0640); err != nil {
		t.Fatal(err)
	}
	if err = copyBackup(t.Context(), src, dst, before.Size()); !errors.Is(err, os.ErrExist) {
		t.Fatalf("target collision: %v", err)
	}
	if v, e := os.ReadFile(dst); e != nil || !bytes.Equal(v, data) {
		t.Fatal("lost previous undo", e)
	}
	if files, e := filepath.Glob(filepath.Join(filepath.Dir(src), "backup-*")); e != nil || len(files) != 0 {
		t.Fatal("leaked temporary files", files, e)
	}
}

func TestDesktopStagedInPlace(t *testing.T) {
	path := fixture(t, "wav", waveFixture("RIFF"))
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	check, err := stagedCheck(f, path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Millisecond)
	if _, err = f.WriteAt([]byte("bad!"), 0); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if now, err := f.Stat(); err == nil && filemove.Unchanged(before, now) {
		t.Skip("filesystem has coarse change times")
	}
	if err = check(); !errors.Is(err, ErrChanged) {
		t.Fatalf("in-place change went undetected: %v", err)
	}
}

func TestDesktopReplacedSource(t *testing.T) {
	data := waveFixture("RIFF")
	path := fixture(t, "wav", data)
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.FileKey == "" {
		t.Skip("no file key")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+".previous"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"must fail"}}}, true); !errors.Is(err, ErrChanged) {
		t.Fatalf("same-stamp replacement: %v", err)
	}
}

func TestDesktopFileAttributes(t *testing.T) {
	path := fixture(t, "wav", waveFixture("RIFF"))
	key := "user.meikotag.test"
	if runtime.GOOS == "darwin" {
		key = "com.apple.metadata:meikotag-test"
	}
	set := func(value string) error { return unix.Setxattr(path, key, []byte(value), 0) }
	if err := set("春"); err == unix.ENOTSUP || err == unix.ENOSYS {
		t.Skip("no filesystem attributes")
	} else if err != nil {
		t.Fatal(err)
	}
	check := func(file, want string) {
		t.Helper()
		var buf [64]byte
		n, e := unix.Getxattr(file, key, buf[:])
		if e != nil || string(buf[:n]) != want {
			t.Fatal("missing attribute", file, e)
		}
	}
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	copy := path + ".copy"
	if err = copyBackup(t.Context(), path, copy, r.Size); err != nil {
		t.Fatal(err)
	}
	check(copy, "春")
	updated, rec, err := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"first"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	check(path, "春")
	check(rec.Backup, "春")
	_, _, err = SaveGuarded(t.Context(), updated, Patch{Tags: Tags{"TITLE": {"second"}}}, true, func() error {
		time.Sleep(4 * time.Millisecond)
		return set("冬")
	})
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("attribute edited during save: %v", err)
	}
	check(path, "冬")
	check(rec.Backup, "春")
	if after, e := Read(path); e != nil || after.Title != "first" {
		t.Fatal("original song lost", e)
	}
}
