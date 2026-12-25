package lyrics

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"meikotag/internal/filemove"
)

var errExportChanged = errors.New("导出文件已变化，请重新选择保存位置")

func Export(path, text string) error { return ExportContext(context.Background(), path, text) }

// ExportContext writes an explicitly selected text copy. Never replace
// symlinks, read-only files or a destination that changed during the write.
func ExportContext(ctx context.Context, path, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !Writable(path) {
		return errors.New("请选择歌词文件扩展名，避免覆盖其他类型文件")
	}
	previous, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if previous != nil && (!previous.Mode().IsRegular() || previous.Mode().Perm()&0200 == 0 || !os.SameFile(previous, previous)) {
		return errors.New("请选择可写的普通歌词文件")
	}
	text = UTF8Text(text)
	if !utf8.ValidString(text) || len(text) > MaxBytes {
		return errors.New("歌词超过 4 MiB 或编码异常")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".meikotag-lyrics-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if tmp != "" {
			_ = os.Remove(tmp)
		}
	}()
	defer f.Close()
	if _, err = io.WriteString(f, text); err != nil {
		return err
	}
	if previous != nil {
		if err = f.Chmod(previous.Mode().Perm()); err != nil {
			return err
		}
	}
	if err = filemove.CopyPathAttributes(path, previous, f); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	staged, err := f.Stat()
	if err != nil {
		return err
	}
	if staged.Size() != int64(len(text)) {
		return errExportChanged
	}
	// Check the same handle in bounded blocks, without allocating a second
	// copy of the (possibly multi-megabyte) UTF-8 document.
	var buf [32768]byte
	for pos := 0; pos < len(text); {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(len(buf), len(text)-pos)
		if _, err = f.ReadAt(buf[:n], int64(pos)); err != nil {
			return err
		}
		if string(buf[:n]) != text[pos:pos+n] {
			return errors.New("导出歌词回读不一致")
		}
		pos += n
	}
	if err = f.Close(); err != nil {
		return err
	}
	current, err := os.Lstat(tmp)
	if err != nil || !filemove.Unchanged(staged, current) {
		return errExportChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = publishLyric(tmp, path, previous); err != nil {
		return err
	}
	tmp = ""
	return nil
}

func publishLyric(tmp, path string, previous os.FileInfo) error {
	if previous == nil {
		return filemove.New(tmp, path)
	}
	current, err := os.Lstat(path)
	if err != nil || !filemove.Unchanged(previous, current) {
		return errExportChanged
	}
	return os.Rename(tmp, path)
}
