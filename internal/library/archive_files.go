package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"meikotag/internal/media"
)

// Every step renames within one directory tree on one volume. Data crosses
// volumes only while producing a verified, private copy. The original
// is retired to its own local backup, never unlinked as a cleanup step.
type archiveStep struct {
	From, To    string
	Key, Digest []byte
	Stamp       media.Stamp
	Temp        bool
	version     string
	info        os.FileInfo
}
type archiveJob struct {
	ID    string
	Ready bool
	Steps []archiveStep

	plan *ArchivePlan
	dirs map[string]os.FileInfo
	buf  []byte
}

func newArchiveJob(p *ArchivePlan) *archiveJob {
	var b [16]byte
	rand.Read(b[:])
	return &archiveJob{ID: fmt.Sprintf("%x", b[:]), plan: p, dirs: map[string]os.FileInfo{}, buf: make([]byte, 256<<10)}
}
func archiveDir(dir string) (os.FileInfo, error) {
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || !os.SameFile(st, st) {
		return nil, fmt.Errorf("无法确认普通目录 · %s", dir)
	}
	return st, nil
}
func (j *archiveJob) remember(dir string, makeDir bool) error {
	if saved, ok := j.dirs[dir]; ok {
		st, e := archiveDir(dir)
		if e != nil || !os.SameFile(st, saved) {
			return fmt.Errorf("目录发生变化 · %s", dir)
		}
		return nil
	}
	if makeDir {
		if e := os.Mkdir(dir, 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return e
		}
	}
	st, e := archiveDir(dir)
	if e != nil {
		return e
	}
	j.dirs[dir] = st
	return nil
}
func (j *archiveJob) parent(path string) error {
	dir := filepath.Dir(path)
	rel, e := filepath.Rel(j.plan.root, dir)
	if e != nil || !filepath.IsLocal(rel) {
		return errors.New("目标路径越界")
	}
	base := j.plan.root
	if e = j.remember(base, false); e != nil {
		return e
	}
	if !os.SameFile(j.dirs[base], j.plan.rootInfo) {
		return media.ErrChanged
	}
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if name == "." {
			continue
		}
		base = filepath.Join(base, name)
		if e = j.remember(base, true); e != nil {
			return e
		}
	}
	return nil
}
func (j *archiveJob) prefix() string { return ".meikotag-archive-" + j.ID + "-" }
func (j *archiveJob) reserve(ctx context.Context) error {
	// Allocate names before copying. The durable staging record contains
	// each file's identity, even while its contents are incomplete.
	for i, v := range j.plan.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := j.remember(filepath.Dir(v.from), false); err != nil {
			return err
		}
		if v.kind != archiveUpdate {
			if err := j.parent(v.to); err != nil {
				return err
			}
			if err := checkDestination(v.to); err != nil {
				return err
			}
		}
		tmp := filepath.Join(filepath.Dir(v.to), fmt.Sprintf("%s%d.tmp", j.prefix(), i))
		f, e := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return e
		}
		info, e := f.Stat()
		closeErr := f.Close()
		if e != nil {
			return e
		}
		key, _, e := media.MoveKeys(tmp, info)
		if e != nil || key == "" {
			if now, err := os.Lstat(tmp); err == nil && sameFileAt(info, now) {
				_ = os.Remove(tmp)
			}
			return fmt.Errorf("无法验证归档临时文件 · %s", tmp)
		}
		j.Steps = append(j.Steps, archiveStep{From: tmp, To: v.to, Key: []byte(key), Temp: true, info: info})
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func archiveCopy(ctx context.Context, dst io.Writer, src io.Reader, buf []byte) (int64, error) {
	var count int64
	for {
		if e := ctx.Err(); e != nil {
			return count, e
		}
		n, e := src.Read(buf)
		if n > 0 {
			w, err := dst.Write(buf[:n])
			if err != nil {
				return count, err
			}
			count += int64(w)
			if n != w {
				return count, io.ErrShortWrite
			}
		}
		if e == io.EOF {
			return count, nil
		}
		if e != nil {
			return count, e
		}
	}
}
func (v archiveFile) unchanged() error {
	now, e := os.Lstat(v.from)
	if e != nil || !sameFileAt(v.info, now) {
		return media.ErrChanged
	}
	key, token, e := media.MoveKeys(v.from, now)
	if e != nil || key != v.key || token != v.version {
		return media.ErrChanged
	}
	return nil
}
func (j *archiveJob) stage(ctx context.Context, i int) error {
	v := j.plan.files[i]
	step := &j.Steps[i]
	if e := v.unchanged(); e != nil {
		return e
	}
	if e := j.remember(filepath.Dir(v.to), false); e != nil {
		return e
	}
	var reader io.Reader
	size := v.info.Size()
	list := v.kind == archiveList || v.kind == archiveUpdate
	if list {
		b, e := j.plan.listBytes(ctx, v)
		if e != nil {
			return e
		}
		size = int64(len(b))
		reader = bytes.NewReader(b)
	} else {
		source, e := os.Open(v.from)
		if e != nil {
			return e
		}
		defer source.Close()
		st, e := source.Stat()
		if e != nil || !sameFileAt(st, v.info) {
			return media.ErrChanged
		}
		reader = io.LimitReader(source, size+1)
	}
	f, e := os.OpenFile(step.From, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !sameFileAt(st, step.info) || st.Size() != 0 {
		return media.ErrChanged
	}
	hash := sha256.New()
	n, e := archiveCopy(ctx, io.MultiWriter(f, hash), reader, j.buf)
	if e != nil {
		return e
	}
	if n != size {
		return media.ErrChanged
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return e
	}
	step.Digest = hash.Sum(nil)
	hash.Reset()
	n, e = archiveCopy(ctx, hash, io.LimitReader(f, size+1), j.buf)
	if e != nil {
		return e
	}
	if n != size || !bytes.Equal(step.Digest, hash.Sum(nil)) {
		return errors.New("归档副本回读不一致")
	}
	if e = f.Chmod(v.info.Mode().Perm()); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if !list {
		if current, err := renameIdentity(step.From); err != nil || !os.SameFile(step.info, current) || current.Size() != size {
			return media.ErrChanged
		}
		// History and pending edits use the original modification timestamp.
		if e = os.Chtimes(step.From, time.Now(), v.info.ModTime()); e != nil {
			return e
		}
	}
	st, e = renameIdentity(step.From)
	if e != nil || !os.SameFile(step.info, st) || st.Size() != size {
		return media.ErrChanged
	}
	if j.plan.move && !list && !v.info.ModTime().Equal(st.ModTime()) {
		return errors.New("目标卷不能保留原时间精度，请改用复制")
	}
	key, version, e := media.MoveKeys(step.From, st)
	if e != nil || string(step.Key) != key {
		return media.ErrChanged
	}
	step.Stamp = media.Stamp{Size: st.Size(), Modified: st.ModTime().UnixNano()}
	step.info, step.version = st, version
	if e = v.unchanged(); e != nil {
		return e
	}
	if v.retire {
		dir := filepath.Dir(v.from)
		if v.kind != archiveBackup {
			dir = filepath.Join(dir, media.BackupFolder)
		}
		if e = j.remember(dir, true); e != nil {
			return e
		}
		leaf := filepath.Base(v.from)
		if len([]rune(leaf)) > 76 {
			leaf = string([]rune(leaf)[:76])
		}
		backup := filepath.Join(dir, fmt.Sprintf("archive-%s-%d-%s.bak", j.ID, i, leaf))
		if e = checkDestination(backup); e != nil {
			return e
		}
		digest := step.Digest
		if list {
			digest = v.list[:]
		}
		j.Steps = append(j.Steps, archiveStep{From: v.from, To: backup, Key: []byte(v.key), Stamp: media.Stamp{Size: v.info.Size(), Modified: v.info.ModTime().UnixNano()}, Digest: digest, info: v.info, version: v.version})
	}
	return nil
}

// Publish new copies first, then retire originals, then install updated
// playlists in the now vacant original slots. Undo uses the reverse order.
func (j *archiveJob) order() {
	steps := make([]archiveStep, 0, len(j.Steps))
	for i, v := range j.plan.files {
		if v.kind != archiveUpdate {
			steps = append(steps, j.Steps[i])
		}
	}
	steps = append(steps, j.Steps[len(j.plan.files):]...)
	for i, v := range j.plan.files {
		if v.kind == archiveUpdate {
			steps = append(steps, j.Steps[i])
		}
	}
	j.Steps = steps
	j.Ready = true
}

// Check the identity and post-rename change token again immediately before
// committing the index. A later step may have taken long enough for an
// earlier destination (including a backup or playlist) to have changed.
func (j *archiveJob) verifyPublished(ctx context.Context) error {
	for _, step := range j.Steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := j.remember(filepath.Dir(step.To), false); err != nil {
			return err
		}
		st, err := regular(step.To, step.Stamp)
		if err != nil || !sameFileAt(step.info, st) {
			return fmt.Errorf("%s · %w", step.To, media.ErrChanged)
		}
		token, err := media.MoveIdentity(step.To, st)
		if err != nil || token == "" || token != step.version {
			return fmt.Errorf("%s · %w", step.To, media.ErrChanged)
		}
	}
	return ctx.Err()
}
func (j *archiveJob) publish(ctx context.Context, step *archiveStep) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	for _, path := range []string{step.From, step.To} {
		if e := j.remember(filepath.Dir(path), false); e != nil {
			return e
		}
	}
	st, e := regular(step.From, step.Stamp)
	if e != nil || !sameFileAt(step.info, st) {
		return media.ErrChanged
	}
	key, ver, e := media.MoveKeys(step.From, st)
	if e != nil || key != string(step.Key) || ver != step.version {
		return media.ErrChanged
	}
	if e = archiveRename(step.From, step.To); e != nil {
		return fmt.Errorf("不能归档到 %s · %w", step.To, e)
	}
	after, e := renameIdentity(step.To)
	if e != nil || !sameFileAt(st, after) {
		return fmt.Errorf("%s · %w", step.To, media.ErrChanged)
	}
	step.version, e = media.MoveIdentity(step.To, after)
	if e != nil || step.version == "" {
		return fmt.Errorf("%s · %w", step.To, media.ErrChanged)
	}
	return nil
}
