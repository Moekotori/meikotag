package library

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

type listPaths map[string]string
type listSnapshot struct {
	path string
	info os.FileInfo
	hash [sha256.Size]byte
}

func (files listPaths) add(path string) error {
	files[pathKey(path)] = path
	if len(files) > 4096 {
		return errors.New("发现超过 4,096 份歌单，请缩小处理范围")
	}
	return nil
}

// Never walk an entire disk implicitly. Direct siblings, the containing
// album folder and conventional playlist folders cover the common layouts.
// Only the additional directory explicitly selected by the user recurses.
func (files listPaths) discover(ctx context.Context, byDir map[string][]int, extra string) error {
	seen := map[string]bool{}
	var scan func(string, bool, int) error
	scan = func(dir string, deep bool, depth int) error {
		if depth > 64 {
			return errors.New("歌单目录层级超过 64 层")
		}
		key := pathKey(dir)
		if done, ok := seen[key]; ok && (done || !deep) {
			return nil
		}
		if len(seen) >= 50000 {
			return errors.New("歌单目录过多，请缩小搜索范围")
		}
		seen[key] = deep
		return readNames(ctx, dir, func(entry os.DirEntry) error {
			if entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if deep && entry.IsDir() {
				return scan(filepath.Join(dir, entry.Name()), true, depth+1)
			}
			if entry.Type().IsRegular() && playlist.Supported(entry.Name()) {
				return files.add(filepath.Join(dir, entry.Name()))
			}
			return nil
		})
	}
	roots := map[string]bool{}
	for dir := range byDir {
		roots[dir] = true
		seen[pathKey(dir)] = false
		parent := filepath.Dir(dir)
		if filepath.Dir(parent) != parent {
			roots[parent] = true
		}
	}
	for dir := range roots {
		if err := scan(dir, false, 0); err != nil {
			return err
		}
		for _, name := range []string{"Playlists", "歌单", "播放列表"} {
			child := filepath.Join(dir, name)
			fi, err := os.Lstat(child)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
				if err = scan(child, false, 0); err != nil {
					return err
				}
			}
		}
	}
	if extra != "" {
		if !filepath.IsAbs(extra) {
			return errors.New("请选择完整的歌单目录路径")
		}
		return scan(filepath.Clean(extra), true, 0)
	}
	return nil
}

func sameFileAt(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}
func readList(path string) (*listSnapshot, []byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("歌单不是普通文件")
	}
	if before.Size() > playlist.MaxBytes {
		return nil, nil, errors.New("歌单超过 16 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !sameFileAt(now, before) {
		return nil, nil, media.ErrChanged
	}
	data, err := io.ReadAll(io.LimitReader(f, playlist.MaxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) != now.Size() {
		return nil, nil, media.ErrChanged
	}
	return &listSnapshot{path: path, info: now, hash: sha256.Sum256(data)}, data, nil
}

func (files listPaths) match(ctx context.Context, plans []RenamePlan, stage func(*listSnapshot, []byte) error) error {
	return files.checkLists(ctx, plans, stage, false)
}

func (files listPaths) checkLists(ctx context.Context, plans []RenamePlan, stage func(*listSnapshot, []byte) error, copyOnly bool) error {
	if len(files) == 0 {
		return nil
	}
	type mapping struct {
		leaf string
		id   int64
	}
	changes := map[string]mapping{}
	rows := map[int64]*RenamePlan{}
	for i := range plans {
		p := &plans[i]
		if p.Err != nil {
			continue
		}
		rows[p.ID] = p
		target := func(from, to string) string {
			if filepath.Dir(from) != filepath.Dir(to) {
				return to
			}
			return filepath.Base(to)
		}
		changes[pathKey(p.From)] = mapping{target(p.From, p.To), p.ID}
		for _, m := range p.Lyrics {
			changes[pathKey(m.From)] = mapping{target(m.From, m.To), p.ID}
		}
	}
	if len(rows) == 0 {
		return nil
	}
	lookup := func(path string) (string, int64) {
		v := changes[pathKey(path)]
		return v.leaf, v.id
	}
	var warnings []string
	budget := 256 << 20
	links := 0
	for _, path := range slices.Sorted(maps.Values(files)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		snap, raw, err := readList(path)
		budget -= len(raw)
		if budget < 0 {
			return errors.New("歌单内容超过 256 MiB，请分批重命名或缩小范围")
		}
		var edited []byte
		var counts map[int64]int
		if err == nil {
			edited, counts, err = playlist.Rewrite(ctx, path, raw, lookup)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			problem := fmt.Errorf("无法核对歌单 %s · %w", path, err)
			for id := range counts {
				rows[id].Err = problem
			}
			warnings = append(warnings, problem.Error())
			continue
		}
		if len(counts) == 0 {
			continue
		}
		links += len(counts)
		if links > 100000 {
			return errors.New("关联歌单条目过多，请分批重命名")
		}
		for id, count := range counts {
			p := rows[id]
			if !copyOnly && snap.info.Mode().Perm()&0200 == 0 {
				p.Err = fmt.Errorf("歌单只读 · %s", path)
			}
			p.Playlists = append(p.Playlists, PlaylistChange{Path: path, Entries: count, source: snap})
		}
		if stage != nil {
			if err = stage(snap, edited); err != nil {
				return fmt.Errorf("无法准备歌单 %s · %w", path, err)
			}
		}
	}
	if len(warnings) > 0 {
		msg := strings.Join(warnings[:min(3, len(warnings))], "\n")
		if len(warnings) > 3 {
			msg += fmt.Sprintf("\n共 %d 份歌单无法核对", len(warnings))
		}
		for _, p := range rows {
			p.Warning = msg
		}
	}
	return nil
}
