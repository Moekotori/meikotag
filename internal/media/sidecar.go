package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// External-tag sources, including complete SACD images, are immutable. One small
// sibling contains a version, source identity and UTF-8 tags followed by the
// exact image bytes. A library probe skips the binary image entirely.
const sideMagic = "MeikoTg1"
const sideEmpty = "MeikoNo1"

type sideDocument struct {
	Source string `json:"source"`
	Tags   Tags   `json:"tags"`
}

func (r *Record) readSidecar(path string, full bool) error {
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !info.Mode().IsRegular() || info.Size() < 12 {
		return errors.New("独立标签文件异常，已保留原件")
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	var header [12]byte
	if _, e = io.ReadFull(f, header[:]); e != nil {
		return e
	}
	if string(header[:8]) != sideMagic {
		return errors.New("相邻的 .meikotag 文件版本不受支持，已保留原件")
	}
	n := int64(binary.LittleEndian.Uint32(header[8:]))
	artSize := info.Size() - 12 - n
	if n > maxBlock || artSize < 0 || artSize > MaxCover {
		return errors.New("独立标签文件长度异常")
	}
	data, e := readAt(f, 12, n)
	if e != nil {
		return e
	}
	var doc sideDocument
	if json.Unmarshal(data, &doc) != nil || doc.Tags == nil {
		return errors.New("独立标签文件已损坏")
	}
	if doc.Source != r.discID {
		return errors.New("独立标签与当前音频不匹配，请核对同名 .meikotag 文件")
	}
	if err := (Patch{Tags: doc.Tags}).Validate(); err != nil {
		return err
	}
	r.companion = true
	r.Cover = nil
	r.HasLyrics = false
	r.Tags = doc.Tags
	r.HasCover = artSize > 0
	if full && artSize > 0 {
		if r.Cover, e = readAt(f, 12+n, artSize); e != nil {
			return e
		}
		if _, e = CheckCover(r.Cover); e != nil {
			return e
		}
	}
	return nil
}

func writeSideTemp(dir string, parts ...[]byte) (string, error) {
	f, e := os.CreateTemp(dir, ".echo-tags-meikotag-*")
	if e != nil {
		return "", e
	}
	for _, part := range parts {
		if _, e = f.Write(part); e != nil {
			break
		}
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		_ = os.Remove(f.Name())
		return "", e
	}
	return f.Name(), nil
}

func sideVersion(path, side string) (Record, error) {
	var r Record
	r.fullRead = true
	r.Path = path
	if !MayHaveCompanion(path) {
		return r, errLayout
	}
	info, err := os.Lstat(path)
	if err != nil {
		return r, err
	}
	if !info.Mode().IsRegular() {
		return r, errLayout
	}
	r.Stamp = Stamp{info.Size(), info.ModTime().UnixNano()}
	f, e := os.Open(path)
	if e != nil {
		return r, e
	}
	defer f.Close()
	r.Format = fileFormat(path)
	if r.Format == "DSF" {
		// The sidecar path accepts only the PSF variant, never native DSD.
		r.Format = dreamcast
	}
	r.Tags = Tags{}
	r.identify(f)
	if reader := extraFormats[r.Format]; reader != nil {
		err = r.readExtra(f, reader, true, side)
	} else {
		err = r.readDisc(f, true, side)
	}
	if err != nil {
		return r, err
	}
	r.finishRead(true)
	return r, nil
}
func saveSidecar(ctx context.Context, old Record, p Patch, backup bool, guard func() error) (Record, Receipt, error) {
	fail := func(e error) (Record, Receipt, error) { return Record{}, Receipt{}, e }
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	path := old.Path
	side := TagPath(path)
	prev, e := sideVersion(path, side)
	if e != nil {
		return fail(e)
	}
	if prev.Revision != old.Revision || prev.Stamp != old.Stamp || prev.companion != old.companion || old.discID == "" || old.Format != prev.Format {
		return fail(ErrChanged)
	}
	tags := prev.Tags.Copy()
	for k, v := range p.Tags {
		if len(v) == 0 {
			delete(tags, k)
		} else {
			tags[k] = v
		}
	}
	if err := (Patch{Tags: tags}).Validate(); err != nil {
		return fail(err)
	}
	art := prev.Cover
	if p.ChangeCover {
		art = p.Cover
	}
	raw, e := json.Marshal(sideDocument{old.discID, tags})
	if e != nil {
		return fail(e)
	}
	header := binary.LittleEndian.AppendUint32([]byte(sideMagic), uint32(len(raw)))
	tmp, e := writeSideTemp(filepath.Dir(side), header, raw, art)
	if e != nil {
		return fail(e)
	}
	defer os.Remove(tmp)
	after, e := sideVersion(path, tmp)
	if e != nil {
		return fail(e)
	}
	if after.Stamp != old.Stamp {
		return fail(ErrChanged)
	}
	if old.Format == RawDSD || old.Format == RawPCM {
		// These fields describe the raw stream and are deliberately editable.
		prev.Rate, prev.Channels, prev.Millis = after.Rate, after.Channels, after.Millis
	}
	if e = verify(prev, after, p); e != nil {
		return fail(e)
	}
	rec := Receipt{Path: path, Before: old.Stamp, After: after.Stamp, BeforeRevision: old.Revision, AfterRevision: after.Revision}
	if backup {
		rec.Backup = backupPath(side)
	}
	recheck := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if guard != nil {
			if err := guard(); err != nil {
				return err
			}
		}
		current, err := sideVersion(path, side)
		if err != nil {
			return err
		}
		if current.Stamp != old.Stamp || current.Revision != old.Revision || current.companion != old.companion || current.Format != old.Format {
			return ErrChanged
		}
		return ctx.Err()
	}
	info, e := os.Lstat(side)
	switch {
	case e == nil:
		if !info.Mode().IsRegular() {
			return fail(errLayout)
		}
		physical := Receipt{Path: side, Backup: rec.Backup, Before: Stamp{info.Size(), info.ModTime().UnixNano()}}
		physical.After, e = FileStamp(tmp)
		if e != nil {
			return fail(e)
		}
		if e = replaceVerified(ctx, tmp, physical, recheck); e != nil {
			return fail(e)
		}
	case errors.Is(e, os.ErrNotExist):
		if e = recheck(); e != nil {
			return fail(e)
		}
		if backup {
			dir := filepath.Dir(rec.Backup)
			if e = checkBackupFolder(dir); e != nil {
				return fail(e)
			}
			marker, err := writeSideTemp(dir, []byte(sideEmpty+old.discID))
			if err != nil {
				return fail(err)
			}
			defer os.Remove(marker)
			if e = os.Rename(marker, rec.Backup); e != nil {
				return fail(e)
			}
		}
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if e = os.Link(tmp, side); e != nil {
			if _, err := os.Lstat(side); !errors.Is(err, os.ErrNotExist) {
				return fail(ErrChanged)
			}
			if e = os.Rename(tmp, side); e != nil {
				return fail(e)
			}
		}
	default:
		return fail(e)
	}
	after.ID, after.LibraryTitle = old.ID, old.LibraryTitle
	return after, rec, nil
}
func restoreSidecar(rec Receipt, guard func() error) (Record, error) {
	if guard != nil {
		if err := guard(); err != nil {
			return Record{}, err
		}
	}
	side := TagPath(rec.Path)
	curr, e := sideVersion(rec.Path, side)
	if e != nil {
		return Record{}, e
	}
	if !curr.companion || curr.Stamp != rec.After || curr.Revision != rec.AfterRevision || rec.BeforeRevision == "" {
		return Record{}, ErrChanged
	}
	info, e := os.Lstat(rec.Backup)
	if e != nil || !info.Mode().IsRegular() {
		return Record{}, errors.New("找不到独立标签备份")
	}
	prior := rec.Backup
	marker := []byte(sideEmpty + curr.discID)
	if info.Size() == int64(len(marker)) {
		data, err := os.ReadFile(prior)
		if err != nil || !bytes.Equal(data, marker) {
			return Record{}, ErrChanged
		}
		prior = ""
	}
	before, e := sideVersion(rec.Path, prior)
	if e != nil || before.Stamp != rec.Before || before.Revision != rec.BeforeRevision {
		return Record{}, ErrChanged
	}
	if prior == "" {
		e = os.Remove(side)
		if e == nil {
			_ = os.Remove(rec.Backup)
		}
	} else {
		e = os.Rename(prior, side)
	}
	if e != nil {
		return Record{}, fmt.Errorf("恢复独立标签 · %w", e)
	}
	return before, nil
}
