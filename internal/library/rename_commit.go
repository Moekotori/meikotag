package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"meikotag/internal/media"
)

type renameStep struct {
	from, to string
	before   os.FileInfo
}
type renameJournal []renameStep

// Every move, including an undo, must fail rather than replace a file that
// another application has created in the meantime.
func (j *renameJournal) move(ctx context.Context, from, to string, before os.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	now, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !sameFileAt(before, now) {
		return fmt.Errorf("%s · %w", from, media.ErrChanged)
	}
	if err = moveNew(from, to); err != nil {
		return fmt.Errorf("无法移动 %s 到 %s · %w", from, to, err)
	}
	*j = append(*j, renameStep{from, to, before})
	after, err := os.Lstat(to)
	if err != nil || !sameFileAt(before, after) {
		return fmt.Errorf("%s · %w", to, media.ErrChanged)
	}
	return nil
}
func (j renameJournal) rollback() error {
	var issue error
	for i := len(j) - 1; i >= 0; i-- {
		step := j[i]
		fi, err := os.Lstat(step.to)
		if err == nil && !sameFileAt(step.before, fi) {
			err = media.ErrChanged
		}
		if err == nil {
			err = moveNew(step.to, step.from)
		}
		if err != nil {
			issue = errors.Join(issue, fmt.Errorf("回退失败，请核对 %s · %w", step.to, err))
		}
	}
	return issue
}

type stagedList struct {
	source *listSnapshot
	temp   string
	info   os.FileInfo
	backup string
	digest [sha256.Size]byte
}

func prepareList(src *listSnapshot, raw []byte) (out stagedList, err error) {
	dir := filepath.Dir(src.path)
	f, err := os.CreateTemp(dir, ".meikotag-list-*")
	if err != nil {
		return out, err
	}
	out = stagedList{source: src, temp: f.Name(), digest: sha256.Sum256(raw)}
	defer func() {
		if err != nil {
			f.Close()
			if out.info != nil {
				out.discard()
			} else {
				os.Remove(out.temp)
			}
		}
	}()
	if _, err = f.Write(raw); err != nil {
		return out, err
	}
	// Brand new exports keep CreateTemp's private permissions.
	if src.info != nil {
		if err = f.Chmod(src.info.Mode().Perm()); err != nil {
			return out, err
		}
	}
	if err = f.Sync(); err != nil {
		return out, err
	}
	if err = f.Close(); err != nil {
		return out, err
	}
	written, readback, err := readList(out.temp)
	if err != nil {
		return out, err
	}
	out.info = written.info
	if !bytes.Equal(readback, raw) {
		return out, errors.New("临时歌单回读不一致")
	}
	// Each replacement keeps its own backup; a future rename must not
	// overwrite a previous good copy or an audio file's restore receipt.
	leaf := filepath.Base(src.path)
	if len([]rune(leaf)) > 100 {
		leaf = string([]rune(leaf)[:100])
	}
	key := strings.TrimPrefix(filepath.Base(out.temp), ".meikotag-list-")
	out.backup = filepath.Join(dir, media.BackupFolder, leaf+"."+key+".bak")
	return out, nil
}

func (f stagedList) discard() {
	if info, err := os.Lstat(f.temp); err == nil && sameFileAt(info, f.info) {
		os.Remove(f.temp)
	}
}
func verifyList(path string, info os.FileInfo, hash [sha256.Size]byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !sameFileAt(info, now) {
		return media.ErrChanged
	}
	h := sha256.New()
	if _, err = io.Copy(h, io.LimitReader(f, info.Size()+1)); err != nil {
		return err
	}
	if !bytes.Equal(h.Sum(nil), hash[:]) {
		return fmt.Errorf("歌单内容已变动 · %s · %w", path, media.ErrChanged)
	}
	return nil
}
func (f stagedList) publish(ctx context.Context, j *renameJournal) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(f.backup)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("歌单备份目录不可用 · %s", dir)
	}
	if err = j.move(ctx, f.source.path, f.backup, f.source.info); err != nil {
		return err
	}
	if err = verifyList(f.backup, f.source.info, f.source.hash); err != nil {
		return err
	}
	if err = j.move(ctx, f.temp, f.source.path, f.info); err != nil {
		return err
	}
	return verifyList(f.source.path, f.info, f.digest)
}
