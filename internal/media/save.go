package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const BackupFolder = ".meikotag-backups"

var writeLock sync.Mutex
var ErrChanged = errors.New("文件已被其他程序更改，请重新读取后再编辑")

type Receipt struct {
	Path, Backup                  string
	Before, After                 Stamp
	BeforeRevision, AfterRevision string
}

func backupPath(path string) string {
	return filepath.Join(filepath.Dir(path), BackupFolder, filepath.Base(path)+".bak")
}

type cancellable struct {
	ctx context.Context
	io.Reader
}

func (c cancellable) Read(b []byte) (int, error) {
	if e := c.ctx.Err(); e != nil {
		return 0, e
	}
	return c.Reader.Read(b)
}

var bufPool = sync.Pool{New: func() any { b := make([]byte, 512<<10); return &b }}

func copySections(ctx context.Context, dst, src *os.File, size int64, parts []splice) error {
	buf := bufPool.Get().(*[]byte)
	defer bufPool.Put(buf)
	pos := int64(0)
	for _, p := range append(parts, splice{size, size, nil}) {
		if p.start < pos || p.end < p.start || p.end > size {
			return errLayout
		}
		section := io.NewSectionReader(src, pos, p.start-pos)
		n, e := io.CopyBuffer(struct{ io.Writer }{dst}, cancellable{ctx, section}, *buf)
		if e != nil {
			return e
		}
		if n != p.start-pos {
			return io.ErrUnexpectedEOF
		}
		if _, e = dst.Write(p.data); e != nil {
			return e
		}
		pos = p.end
	}
	return nil
}
func isChunked(format string) bool {
	switch format {
	case "WAV", "WAVE", "RIFX", "RF64", "BW64", "W64", "DSF", "DFF", "DSD", "DSDIFF", "AAC", "AIF", "AIFF", "AIFC":
		return true
	}
	return false
}
func sameFile(path string, stamp Stamp) error {
	now, e := FileStamp(path)
	if e != nil {
		return e
	}
	if stamp != now {
		return ErrChanged
	}
	return nil
}
func verify(old, after Record, p Patch) error {
	if old.Rate > 0 && after.Rate != old.Rate || old.Channels > 0 && after.Channels != old.Channels ||
		old.Millis > 0 && (old.Millis-after.Millis > 1200 || after.Millis-old.Millis > 1200) {
		return errors.New("写入后音频参数不一致，原文件未替换")
	}
	for k, v := range p.Tags {
		if strings.HasPrefix(k, "SYLT:") && old.SupportsSYLT() && len(v) == 1 && len(after.Tags[k]) == 1 {
			// SYLT stores integer milliseconds, independent of the number of
			// decimal digits typed in the editor.
			desc := strings.TrimPrefix(k, "SYLT:")
			before, e1 := syltPayload(3, desc, v[0])
			again, e2 := syltPayload(3, desc, after.Tags.First(k))
			if e1 == nil && e2 == nil && bytes.Equal(before, again) {
				continue
			}
		}
		if !slices.Equal(v, after.Tags[k]) {
			return fmt.Errorf("%s 不支持该 %s 值或已改变内容，原文件未替换", old.Format, k)
		}
	}
	for k, v := range old.Tags {
		if _, changed := p.Tags[k]; changed {
			continue
		}
		if !slices.Equal(v, after.Tags[k]) {
			return fmt.Errorf("原标签 %s 在回读时发生变化，已取消替换", k)
		}
	}
	if p.ChangeCover {
		if len(p.Cover) > 0 && !bytes.Equal(p.Cover, after.Cover) {
			return errors.New("封面回读不一致，已取消替换")
		}
		if len(p.Cover) == 0 && (len(old.Cover) > 0 || old.artDigest != [32]byte{}) && old.SameCover(after.Cover) {
			return errors.New("封面未移除，已取消替换")
		}
	} else if old.HasCover != after.HasCover || !old.SameCover(after.Cover) {
		return errors.New("原封面发生变化，已取消替换")
	}
	return nil
}

// Save always prepares and verifies a sibling file before the final rename.
// A .bak is the exact previous file, not a reconstructed map of its tags.
func Save(ctx context.Context, old Record, p Patch, backup bool) (Record, Receipt, error) {
	return SaveGuarded(ctx, old, p, backup, nil)
}

// SaveGuarded checks application-specific constraints again after the
// potentially lengthy copy, immediately before replacing the original.
func SaveGuarded(ctx context.Context, old Record, p Patch, backup bool, guard func() error) (Record, Receipt, error) {
	writeLock.Lock()
	defer writeLock.Unlock()
	fail := func(e error) (Record, Receipt, error) { return Record{}, Receipt{}, e }
	if p.Empty() {
		return old, Receipt{}, nil
	}
	if err := p.Validate(); err != nil {
		return fail(err)
	}
	path := old.Path
	if !Supported(path) {
		return fail(errLayout)
	}
	if old.ExternalTags() {
		return saveSidecar(ctx, old, p, backup, guard)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return fail(err)
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0200 == 0 {
		return fail(errors.New("请选择可写的普通音频文件"))
	}
	if err = sameFile(path, old.Stamp); err != nil {
		return fail(err)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if err = checkRevision(old); err != nil {
		return fail(err)
	}
	src, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer src.Close()
	var parts []splice
	native := isChunked(old.Format) || matroska(old.Format) || old.nativeMP3 || old.Format == "TAK" || old.Format == "CAF" || old.flac || old.oggFLAC
	switch {
	case old.oggFLAC:
		// Written as a packet stream below.
	case old.flac:
		parts, err = flacChanges(src, old, p)
	case old.Format == "TAK":
		parts, err = takChanges(src, old, p)
	case old.Format == "CAF":
		parts, err = cafChanges(src, old, p)
	case matroska(old.Format):
		parts, err = mkChanges(src, old, p)
	case native:
		r := Record{Summary: Summary{Path: path, Format: old.Format, Stamp: old.Stamp}, Tags: make(Tags)}
		l := layout{src: src, r: &r, full: true, preparing: true}
		if old.nativeMP3 {
			err = l.mp3()
		} else {
			err = l.inspect()
		}
		if err != nil {
			return fail(err)
		}
		parts, err = l.edits(p)
	}
	if err != nil {
		return fail(err)
	}
	// ECHO ignores .echo-tags-* while its folder watcher is running.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".echo-tags-meikotag-*"+filepath.Ext(path))
	if err != nil {
		return fail(err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if old.oggFLAC {
		err = writeOggFLAC(ctx, tmp, src, old, p)
	} else {
		err = copySections(ctx, tmp, src, old.Size, parts)
	}
	src.Close()
	closeErr := tmp.Close()
	if err != nil {
		return fail(err)
	}
	if closeErr != nil {
		return fail(closeErr)
	}
	if !native {
		if err = genericWrite(ctx, name, old, p); err != nil {
			return fail(err)
		}
	}
	if err = os.Chmod(name, fi.Mode().Perm()); err != nil {
		return fail(err)
	}
	after, err := Read(name)
	if err != nil {
		return fail(fmt.Errorf("回读失败 · %w", err))
	}
	if err = verify(old, after, p); err != nil {
		return fail(err)
	}
	ready, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return fail(err)
	}
	err = ready.Sync()
	ready.Close()
	if err != nil {
		return fail(err)
	}
	if err = sameFile(path, old.Stamp); err != nil {
		return fail(err)
	}
	receipt := Receipt{Path: path, Before: old.Stamp, After: after.Stamp, BeforeRevision: old.Revision, AfterRevision: after.Revision}
	if backup {
		receipt.Backup = backupPath(path)
	}
	// A guard may block on another program's database. Check the file
	// after that wait and after staging the backup, not just before copying.
	if err = replaceVerified(ctx, name, receipt, guard, func() error {
		current, e := os.Lstat(path)
		if e != nil || !os.SameFile(fi, current) || !current.Mode().IsRegular() {
			return ErrChanged
		}
		return checkRevision(old)
	}); err != nil {
		return fail(err)
	}
	after.token = fileToken(path)
	after.Path, after.ID, after.LibraryTitle = path, old.ID, old.LibraryTitle
	return after, receipt, nil
}

// Keep the last successful undo available if the file is locked at the
// final rename or a cancellation arrives during a large backup copy.
func replaceVerified(ctx context.Context, name string, r Receipt, guards ...func() error) (err error) {
	if r.Backup != "" {
		dir := filepath.Dir(r.Backup)
		if err = checkBackupFolder(dir); err != nil {
			return fmt.Errorf("未能创建备份目录 · %w", err)
		}
		previous := ""
		if info, statErr := os.Lstat(r.Backup); statErr == nil {
			if !info.Mode().IsRegular() {
				return errors.New("备份路径已被占用，原文件未替换")
			}
			f, e := os.CreateTemp(dir, "previous-*")
			if e != nil {
				return e
			}
			previous = f.Name()
			f.Close()
			if err = os.Rename(r.Backup, previous); err != nil {
				os.Remove(previous)
				return fmt.Errorf("无法保留上一版备份 · %w", err)
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		created := false
		defer func() {
			if err == nil {
				if previous != "" {
					os.Remove(previous)
				}
				return
			}
			if previous != "" {
				if restoreErr := os.Rename(previous, r.Backup); restoreErr != nil {
					err = fmt.Errorf("%w，上一版备份保留在 %s · %v", err, previous, restoreErr)
				}
			} else if created {
				os.Remove(r.Backup)
			}
		}()
		if err = makeBackup(ctx, r.Path, r.Backup, r.Before.Size); err != nil {
			return fmt.Errorf("未能创建备份 · %w", err)
		}
		created = true
	}
	return renameVerified(ctx, name, r.Path, r.After, r.Before, os.Rename, guards...)
}

// A scanner may briefly open either file without FILE_SHARE_DELETE.
// Retry just the final rename. The existing backup rollback still owns
// every failure, including cancellation and changes during the wait.
func renameVerified(ctx context.Context, name, path string, source, target Stamp, rename func(string, string) error, guards ...func() error) error {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 0 {
			if err := sameFile(name, source); err != nil {
				return err
			}
			for _, p := range []string{name, path} {
				if fi, e := os.Lstat(p); e != nil || !fi.Mode().IsRegular() {
					return ErrChanged
				}
			}
		}
		if err := sameFile(path, target); err != nil {
			return err
		}
		for _, check := range guards {
			if check != nil {
				if err := check(); err != nil {
					return err
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		err := rename(name, path)
		if err == nil {
			return nil
		}
		// ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION, ERROR_LOCK_VIOLATION.
		if runtime.GOOS != "windows" || attempt >= 3 || !(errors.Is(err, syscall.Errno(5)) || errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))) {
			return fmt.Errorf("替换失败，请关闭正在使用该文件的程序 · %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After((5 << attempt) * time.Millisecond):
		}
	}
}

func checkBackupFolder(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errLayout
	}
	return nil
}
func makeBackup(ctx context.Context, path, dest string, size int64) error {
	dir := filepath.Dir(dest)
	f, err := os.CreateTemp(dir, "backup-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	f.Close()
	if err = os.Remove(temp); err != nil {
		return err
	}
	if err = os.Link(path, temp); err != nil {
		orig, e := os.Open(path)
		if e != nil {
			return e
		}
		defer orig.Close()
		dst, e := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		e = copySections(ctx, dst, orig, size, nil)
		if e == nil {
			e = dst.Sync()
		}
		ce := dst.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if fi, e := orig.Stat(); e == nil {
			if e = os.Chtimes(temp, fi.ModTime(), fi.ModTime()); e != nil {
				return e
			}
		}
	}
	return os.Rename(temp, dest)
}

func Restore(receipt Receipt) (Record, error) { return RestoreGuarded(receipt, nil) }
func RestoreGuarded(receipt Receipt, guard func() error) (Record, error) {
	writeLock.Lock()
	defer writeLock.Unlock()
	if MayHaveCompanion(receipt.Path) && receipt.Backup == backupPath(TagPath(receipt.Path)) {
		return restoreSidecar(receipt, guard)
	}
	if receipt.Backup == "" || receipt.Backup != backupPath(receipt.Path) || strings.TrimSpace(receipt.Path) == "" {
		return Record{}, errors.New("没有可用备份")
	}
	if err := sameFile(receipt.Path, receipt.After); err != nil {
		return Record{}, err
	}
	if err := sameFile(receipt.Backup, receipt.Before); err != nil {
		return Record{}, err
	}
	if fi, e := os.Lstat(receipt.Backup); e != nil || !fi.Mode().IsRegular() {
		return Record{}, errLayout
	}
	validate := func() error {
		if guard != nil {
			if err := guard(); err != nil {
				return err
			}
		}
		for _, v := range []struct{ path, rev string }{{receipt.Path, receipt.AfterRevision}, {receipt.Backup, receipt.BeforeRevision}} {
			if v.rev == "" {
				continue
			}
			record, e := readAs(v.path, receipt.Path, true)
			if e != nil || record.Revision != v.rev {
				return ErrChanged
			}
		}
		return nil
	}
	if err := renameVerified(context.Background(), receipt.Backup, receipt.Path, receipt.Before, receipt.After, os.Rename, validate); err != nil {
		return Record{}, err
	}
	return Read(receipt.Path)
}
