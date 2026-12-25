package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

type SplitFile struct {
	Filename string
	Frame    int64 // CD sectors, 75 per second, relative to the selected source
	Tags     Tags
}

func splitSource(r Record) error {
	if r.Rate <= 0 || r.Millis <= 0 || r.Bits > 24 || r.ExternalTags() {
		return errors.New("请选择有明确采样率和时长的本地整轨音频，分轨最高支持 24 位")
	}
	if st, e := os.Lstat(r.Path); e != nil || !st.Mode().IsRegular() {
		return ErrChanged
	}
	if r.token != "" {
		if !SameToken(r.Path, r.token) {
			return ErrChanged
		}
	} else if r.FileKey != "" {
		f, e := os.Open(r.Path)
		if e != nil {
			return e
		}
		key := fileKey(f)
		f.Close()
		if key != r.FileKey {
			return ErrChanged
		}
	}
	return sameFile(r.Path, r.Stamp)
}
func flacSamples(path string) (int64, error) {
	f, e := os.Open(path)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	b, e := readAt(f, 0, 26)
	if e != nil {
		return 0, e
	}
	if string(b[:4]) != "fLaC" || be.Uint32(b[4:])&0x7fffffff != 34 {
		return 0, errLayout
	}
	n := int64(be.Uint64(b[18:]) & 0xfffffffff)
	if n <= 0 {
		return 0, errLayout
	}
	return n, nil
}

func splitAvailable(path string) error {
	// A leftover sidecar or restore file could otherwise be associated
	// with an unrelated new track as soon as it enters the library.
	for _, candidate := range []string{path, TagPath(path), backupPath(path), backupPath(TagPath(path))} {
		if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
			return fmt.Errorf("目标或关联文件已存在，或无法检查 · %s", filepath.Base(candidate))
		}
	}
	return nil
}

func sameSplitFolder(path string, observed os.FileInfo) bool {
	st, e := os.Lstat(path)
	return e == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0 && os.SameFile(st, observed)
}

func publishSplit(ctx context.Context, r Record, target string) error {
	f, err := pinStaged(r.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	check, err := stagedCheck(f, r.Path)
	if err != nil {
		return err
	}
	key, token := keyAndToken(f)
	if r.FileKey != "" && key != r.FileKey || r.token != "" && token != r.token {
		return ErrChanged
	}
	if err = sameFile(r.Path, r.Stamp); err != nil {
		return err
	}
	if err = splitAvailable(target); err != nil {
		return err
	}
	if err = check(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return publishNew(r.Path, target)
}

// The staging directory belongs to this job. Verify every file and its
// exact sample interval before publishing any of them, never overwrite a
// destination that appeared after preflight.
func ExportSplit(ctx context.Context, r Record, dir string, tracks []SplitFile, render func(context.Context, string, []int64, []string) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if e := splitSource(r); e != nil {
		return 0, e
	}
	if len(tracks) == 0 || len(tracks) > 100 || !filepath.IsAbs(dir) {
		return 0, errors.New("请选择有效目录和分轨范围")
	}
	parent, e := os.Lstat(dir)
	if e != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 || !os.SameFile(parent, parent) {
		return 0, errors.New("请选择普通输出目录")
	}
	seen := map[string]bool{}
	names, targets := make([]string, len(tracks)), make([]string, len(tracks))
	starts := make([]int64, len(tracks))
	for i, t := range tracks {
		k := strings.ToLower(t.Filename)
		if seen[k] || !filepath.IsLocal(t.Filename) || filepath.Base(k) != k || filepath.Ext(k) != ".flac" || strings.ContainsAny(k, "\\/:*?\"<>|\x00") || len(utf16.Encode([]rune(k))) > 255 {
			return 0, fmt.Errorf("第 %d 轨文件名无效或重复", i+1)
		}
		seen[k] = true
		targets[i] = filepath.Join(dir, t.Filename)
		if err := splitAvailable(targets[i]); err != nil {
			return 0, err
		}
		if t.Frame < 0 || t.Frame > 999*60*75 || t.Frame*1000 >= r.Millis*75 || i > 0 && t.Frame <= tracks[i-1].Frame {
			return 0, errors.New("分轨起点超出源音频或未递增")
		}
		starts[i] = (t.Frame*int64(r.Rate) + 37) / 75
		names[i] = fmt.Sprintf("%03d.flac", i)
		if err := (Patch{Tags: t.Tags}).Validate(); err != nil {
			return 0, err
		}
	}
	stage, err := os.MkdirTemp(dir, ".echo-tags-meikotag-split-")
	if err != nil {
		return 0, err
	}
	stageInfo, err := os.Lstat(stage)
	if err != nil || !stageInfo.IsDir() || stageInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(stageInfo, stageInfo) {
		return 0, ErrChanged
	}
	// Remove only our known outputs and their temporary Save receipts.
	// An unexpected entry or a replaced directory must survive cleanup.
	defer func() {
		if !sameSplitFolder(stage, stageInfo) {
			return
		}
		backups := filepath.Join(stage, BackupFolder)
		folder, e := os.Lstat(backups)
		ok := e == nil && folder.IsDir() && folder.Mode()&os.ModeSymlink == 0
		for _, name := range names {
			path := filepath.Join(stage, name)
			_ = os.Remove(path)
			if ok {
				_ = os.Remove(backupPath(path))
			}
		}
		if ok {
			_ = os.Remove(backups)
		}
		_ = os.Remove(stage)
	}()
	if !sameSplitFolder(dir, parent) {
		return 0, ErrChanged
	}
	if err = render(ctx, stage, starts, names); err != nil {
		return 0, err
	}
	checked := make([]Record, len(names))
	for i, name := range names {
		if e := ctx.Err(); e != nil {
			return 0, e
		}
		if !sameSplitFolder(stage, stageInfo) {
			return 0, ErrChanged
		}
		path := filepath.Join(stage, name)
		if st, e := os.Lstat(path); e != nil || !st.Mode().IsRegular() {
			return 0, errLayout
		}
		track, e := Read(path)
		if e != nil {
			return 0, e
		}
		if !track.flac || track.Rate != r.Rate || r.Channels > 0 && track.Channels != r.Channels {
			return 0, errors.New("分轨采样率或声道发生变化")
		}
		n, e := flacSamples(path)
		if e != nil {
			return 0, e
		}
		if i+1 < len(names) {
			if n != starts[i+1]-starts[i] {
				return 0, fmt.Errorf("第 %d 轨采样数不符", i+1)
			}
		} else if r.flac {
			total, e := flacSamples(r.Path)
			if e != nil || n+starts[i] != total {
				return 0, errors.New("末轨结束位置与整轨采样数不符")
			}
		} else {
			delta := (n+starts[i])*1000/int64(r.Rate) - r.Millis
			if delta < -1200 || delta > 1200 {
				return 0, errors.New("末轨时长与整轨不符")
			}
		}
		if len(tracks[i].Tags) == 0 {
			return 0, errors.New("缺少分轨标签")
		}
		checked[i], _, e = Save(ctx, track, Patch{Tags: tracks[i].Tags}, true)
		if e != nil {
			return 0, e
		}
	}
	if err = splitSource(r); err != nil {
		return 0, err
	}
	for i, rec := range checked {
		if e := ctx.Err(); e != nil {
			return i, e
		}
		if !sameSplitFolder(dir, parent) || !sameSplitFolder(stage, stageInfo) {
			return i, ErrChanged
		}
		if err := publishSplit(ctx, rec, targets[i]); err != nil {
			return i, err
		}
	}
	return len(tracks), nil
}
