package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"meikotag/internal/filemove"
)

// ExportCover replaces only a confirmed, unchanged, regular destination.
// Keep the existing image intact until the complete sibling is durable.
func ExportCover(ctx context.Context, path string, data []byte) error {
	return exportCover(ctx, path, data, nil)
}

// ExportNewCover publishes only into an empty slot, after a final caller
// check against the library that owns the image.
func ExportNewCover(ctx context.Context, path string, data []byte, guard func() error) error {
	if guard == nil {
		return os.ErrInvalid
	}
	return exportCover(ctx, path, data, guard)
}

func exportCover(ctx context.Context, path string, data []byte, guard func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := CheckCover(data); err != nil {
		return err
	}
	previous, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	mode := os.FileMode(0644)
	if previous != nil {
		if guard != nil {
			return os.ErrExist
		}
		if !previous.Mode().IsRegular() || previous.Mode().Perm()&0200 == 0 {
			return errors.New("请选择可写的普通图片文件")
		}
		mode = previous.Mode().Perm()
		// Materialize the identity before a possible replacement on Windows.
		if !os.SameFile(previous, previous) {
			return ErrChanged
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".echo-tags-meikotag-cover-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()
	if _, err = io.Copy(f, cancellable{ctx, bytes.NewReader(data)}); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if err = filemove.CopyPathAttributes(path, previous, f); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	pin, err := pinStaged(tmp)
	if err != nil {
		return err
	}
	defer pin.Close()
	info, err := pin.Stat()
	if err != nil {
		return err
	}
	if info.Size() != int64(len(data)) {
		return ErrChanged
	}
	check, err := stagedCheck(pin, tmp)
	if err != nil {
		return err
	}
	var buf [32768]byte
	for len(data) > 0 {
		if err = ctx.Err(); err != nil {
			return err
		}
		block := buf[:min(len(buf), len(data))]
		if _, err = io.ReadFull(pin, block); err != nil {
			return err
		}
		if !bytes.Equal(data[:len(block)], block) {
			return errors.New("导出图片回读不一致")
		}
		data = data[len(block):]
	}
	if guard != nil {
		if err = guard(); err != nil {
			return err
		}
	}
	if err = check(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if previous == nil {
		return publishNew(tmp, path)
	}
	current, err := os.Lstat(path)
	if err != nil || !filemove.Unchanged(previous, current) {
		return ErrChanged
	}
	return os.Rename(tmp, path)
}
