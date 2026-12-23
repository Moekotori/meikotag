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
	"syscall"
	"time"
)

const BackupFolder = ".meikotag-backups"

var ErrChanged = errors.New("文件已被其他程序更改，请重新读取后再编辑")

type Receipt struct {
	Path, Backup                  string
	Before, After                 Stamp
	BeforeRevision, AfterRevision string
}

// SidecarBackup identifies the restore target from the receipt, even when
// the container supports both native tags and a companion.
func (r Receipt) SidecarBackup() bool {
	return MayHaveCompanion(r.Path) && r.Backup == backupPath(TagPath(r.Path))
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

// Fill one shared output block across splice boundaries. Small headers,
// tags and the start of the next audio span now use a single write. Large
// replacement blocks can go directly to disk without another image copy.
func copySections(ctx context.Context, dst, src *os.File, size int64, parts []splice) error {
	block := borrowBlock()
	defer block.release()
	buf := block[:]
	used := 0
	pos := int64(0)
	for i := 0; i <= len(parts); i++ {
		p := splice{start: size, end: size}
		if i < len(parts) {
			p = parts[i]
		}
		if p.start < pos || p.end < p.start || p.end > size {
			return errLayout
		}
		data := p.data
		for pos < p.start || len(data) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			switch {
			case pos < p.start:
				n := min(p.start-pos, int64(len(buf)-used))
				if _, err := src.ReadAt(buf[used:used+int(n)], pos); err != nil {
					if err == io.EOF {
						return io.ErrUnexpectedEOF
					}
					return err
				}
				pos += n
				used += int(n)
			case used == 0 && len(data) >= len(buf):
				if _, err := dst.Write(data[:len(buf)]); err != nil {
					return err
				}
				data = data[len(buf):]
			default:
				n := copy(buf[used:], data)
				used += n
				data = data[n:]
			}
			if used == len(buf) {
				if _, err := dst.Write(buf); err != nil {
					return err
				}
				used = 0
			}
		}
		pos = p.end
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if used != 0 {
		_, err := dst.Write(buf[:used])
		return err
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
	fail := func(e error) (Record, Receipt, error) { return Record{}, Receipt{}, e }
	if p.Empty() {
		return old, Receipt{}, nil
	}
	if old.nativeMP3 || isChunked(old.Format) || isMP4(old.Format) {
		var e error
		p, e = normalizeNumberEdits(p)
		if e == nil && isMP4(old.Format) {
			p, e = normalizeMP4Numbers(old.Tags, p)
		}
		if e != nil {
			return fail(e)
		}
	}
	if err := p.Validate(); err != nil {
		return fail(err)
	}
	if p.id3Target != 0 && (!old.nativeMP3 || !backup) {
		return fail(errors.New("ID3 版本转换需保留原件备份"))
	}
	if p.Pictures != nil && !old.CanManagePictures() {
		return fail(errors.New("此文件不支持多图写入"))
	}
	path := old.Path
	external := old.UsesCompanion(p)
	extra, supported := audioTypes[extension(path)]
	if !supported || extra != nil && !external && (old.Format != fileFormat(path) || old.discID == "") {
		return fail(errLayout)
	}
	if mpegAudio(old.Format) && (old.Rate <= 0 || old.Channels <= 0) {
		return fail(ErrInvalidAudio)
	}
	after, receipt, err := saveTo(ctx, old, p, backup, guard, external)
	if errors.Is(err, errCompanion) && !external && extraFormats[old.Format] != nil {
		// Reacquire the correct backup identity and recheck both files.
		return saveTo(ctx, old, p, backup, guard, true)
	}
	return after, receipt, err
}

func saveTo(ctx context.Context, old Record, p Patch, backup bool, guard func() error, external bool) (Record, Receipt, error) {
	fail := func(e error) (Record, Receipt, error) { return Record{}, Receipt{}, e }
	path := old.Path
	claim, err := writes.acquireFor(ctx, path, backup, external)
	if err != nil {
		return fail(err)
	}
	defer writes.release(claim)
	if external {
		return saveSidecar(ctx, old, p, backup, guard)
	}
	fi := claim.file
	if fi.Mode().IsRegular() && fi.Mode().Perm()&0200 == 0 && extraFormats[old.Format] != nil {
		return fail(errCompanion)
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
	case extraFormats[old.Format] != nil:
		native = true
		parts, err = extraChanges(src, old, p)
	case old.oggFLAC:
		// Written as a packet stream below.
	case old.flac:
		parts, err = flacChanges(src, old, p)
	case old.Format == "TAK":
		parts, err = apeChanges(src, old, p)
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
	if (old.Format == "MMF" || old.Format == "SMAF") && len(parts) == 2 {
		err = writeSMAF(ctx, tmp, src, parts)
	} else if old.vgz {
		err = writeVGZ(ctx, tmp, src, parts)
	} else if old.oggFLAC {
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
	if extraFormats[old.Format] != nil && (after.Format != old.Format || after.ExternalTags() || after.Codec != old.Codec || after.Bits != old.Bits || after.Millis != old.Millis) {
		return fail(errLayout)
	}
	if p.id3Target != 0 && after.id3Version != p.id3Target {
		return fail(errLayout)
	}
	if err = verify(old, after, p); err != nil {
		return fail(err)
	}
	if p.Pictures != nil {
		got, err := ReadPictures(ctx, after)
		if err != nil {
			return fail(fmt.Errorf("多图回读失败 · %w", err))
		}
		if !got.Equal(p.Pictures) {
			return fail(errors.New("图片顺序、类型、描述或内容回读不一致，已取消替换"))
		}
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
	if after.discID == "" {
		after.token = fileToken(path)
	}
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
			slot, statErr := f.Stat()
			f.Close()
			if statErr != nil {
				os.Remove(previous)
				return statErr
			}
			// A scanner can also briefly hold the old backup during a
			// sequence of saves. Guard both stamps throughout the retry.
			prevStamp := Stamp{info.Size(), info.ModTime().UnixNano()}
			slotStamp := Stamp{slot.Size(), slot.ModTime().UnixNano()}
			if err = renameVerified(ctx, r.Backup, previous, prevStamp, slotStamp, os.Rename); err != nil {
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
	return renameVerified(ctx, name, r.Path, r.After, r.Before, renameMedia, guards...)
}

// A scanner may briefly open either file without FILE_SHARE_DELETE.
// Retry just the guarded rename. The existing backup rollback still owns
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
	// replaceVerified has already moved any previous backup aside. A
	// hard link publishes the complete original atomically and never
	// overwrites a file created by another program in the meantime.
	if err := os.Link(path, dest); err == nil || errors.Is(err, os.ErrExist) {
		return err
	}
	// On filesystems without hard links, publish only a complete synced copy.
	orig, err := os.Open(path)
	if err != nil {
		return err
	}
	defer orig.Close()
	dst, err := os.CreateTemp(filepath.Dir(dest), "backup-*")
	if err != nil {
		return err
	}
	temp := dst.Name()
	defer os.Remove(temp)
	err = copySections(ctx, dst, orig, size, nil)
	if err == nil {
		err = dst.Sync()
	}
	closeErr := dst.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	fi, err := orig.Stat()
	if err != nil {
		return err
	}
	if err = os.Chtimes(temp, fi.ModTime(), fi.ModTime()); err != nil {
		return err
	}
	return os.Rename(temp, dest)
}

func Restore(receipt Receipt) (Record, error) { return RestoreGuarded(receipt, nil) }
func RestoreGuarded(receipt Receipt, guard func() error) (Record, error) {
	sidecar := receipt.SidecarBackup()
	// An old or malformed receipt must never replace a read-only source.
	// A .dsd can also be a native DSF/DFF with an ordinary audio backup.
	extra := audioTypes[extension(receipt.Path)] != nil
	if !sidecar && (extra && embeddedEditors[fileFormat(receipt.Path)].changes == nil || pathIsISO(receipt.Path)) {
		return Record{}, errors.New("此格式只能恢复独立标签备份")
	}
	if receipt.Backup == "" || !sidecar && receipt.Backup != backupPath(receipt.Path) || strings.TrimSpace(receipt.Path) == "" {
		return Record{}, errors.New("没有可用备份")
	}
	claim, err := writes.acquireFor(context.Background(), receipt.Path, true, sidecar)
	if err != nil {
		return Record{}, err
	}
	defer writes.release(claim)
	if sidecar {
		return restoreSidecar(receipt, guard)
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
		var format string
		for _, v := range []struct{ path, rev string }{{receipt.Path, receipt.AfterRevision}, {receipt.Backup, receipt.BeforeRevision}} {
			// A .dsf may also contain a Dreamcast sound program. Check
			// both files even if a legacy receipt has no revision.
			if v.rev == "" && !extra && extension(receipt.Path) != "dsf" {
				continue
			}
			record, e := readAs(v.path, receipt.Path, true)
			if e != nil || record.ExternalTags() || (extra || record.SoundProgram()) && v.rev == "" || format != "" && format != record.Format || v.rev != "" && record.Revision != v.rev {
				return ErrChanged
			}
			format = record.Format
		}
		return nil
	}
	if err := renameVerified(context.Background(), receipt.Backup, receipt.Path, receipt.Before, receipt.After, renameMedia, validate); err != nil {
		return Record{}, err
	}
	return Read(receipt.Path)
}
