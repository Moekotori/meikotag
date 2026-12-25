package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

// OpenEchoSelection never expands a folder, playlist or a partially failed scan
// into a completion request. Resolve existing and newly indexed files alike.
func (s *Store) OpenEchoSelection(ctx context.Context, paths []string, report func(Progress)) (Order, *media.Record, bool, error) {
	return s.OpenEchoRequest(ctx, "", paths, report)
}

// Guard the launching library for this editor session without changing
// persistent imports, including when this track has never been linked.
func (s *Store) OpenEchoRequest(ctx context.Context, source string, paths []string, report func(Progress)) (Order, *media.Record, bool, error) {
	if len(paths) == 0 {
		return Order{}, nil, false, errors.New("ECHO 未选中歌曲")
	}
	// Match the path keys used by ImportEcho and ordinary Explorer file drops.
	files := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, raw := range paths {
		path := filepath.Clean(echo.Canonical(raw))
		if seen[path] {
			continue
		}
		seen[path] = true
		files = append(files, path)
		if err := ctx.Err(); err != nil {
			return Order{}, nil, false, err
		}
		if !filepath.IsAbs(path) || singleAudioFile([]string{path}) == "" {
			return Order{}, nil, false, fmt.Errorf("无法补全此文件 · %s", filepath.Base(path))
		}
	}
	var refs []echo.Ref
	manualGame := false
	if source != "" {
		c, err := echo.Open(echo.Source{Path: source})
		if err != nil {
			return Order{}, nil, false, err
		}
		defer c.Close()
		for _, path := range files {
			ref, err := c.MatchSelection(ctx, path)
			if err == nil && ref.ID == "" {
				err = fmt.Errorf("ECHO 曲目已变化，请先增量扫描 · %s", filepath.Base(path))
			}
			if err == nil {
				err = c.CheckCompletion(ctx, ref)
				if len(files) == 1 && errors.Is(err, media.ErrRhythmGame) {
					// CheckCompletion returns before the write queue check for game
					// tracks. Manual lyric editing must still pass that check.
					manualGame = true
					err = c.Check(ctx, ref)
				}
			}
			if err != nil {
				return Order{}, nil, false, err
			}
			refs = append(refs, ref)
		}
	}
	bind := func(ids []int64) Order {
		if len(refs) > 0 {
			guards := make(map[int64]echo.Ref, len(ids))
			for i, id := range ids {
				guards[id] = refs[i]
			}
			s.selectionMu.Lock()
			s.selection = guards
			s.selectionMu.Unlock()
		}
		return IndexedIDs(ids)
	}
	p, record, err := s.openForEdit(ctx, files, report, manualGame)
	if err != nil {
		return Order{}, nil, false, err
	}
	if p.Blocked > 0 {
		return Order{}, nil, false, errors.New("音游歌曲请单独打开，仅支持歌词补全")
	}
	if p.Failed != 0 || p.Stored+p.Skipped != len(files) {
		return Order{}, nil, false, fmt.Errorf("未能载入全部 ECHO 选曲，已取消补全 · %s", p.LastError)
	}
	if len(files) == 1 && p.FirstID != 0 {
		return bind([]int64{p.FirstID}), record, p.ManualRhythm, nil
	}
	stmt, err := s.db.PrepareContext(ctx, "SELECT id FROM tracks WHERE path=? AND id NOT IN rhythm_hidden")
	if err != nil {
		return Order{}, nil, false, err
	}
	defer stmt.Close()
	ids := make([]int64, len(files))
	for i, path := range files {
		if err = stmt.QueryRowContext(ctx, path).Scan(&ids[i]); err != nil {
			return Order{}, nil, false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Order{}, nil, false, err
	}
	return bind(ids), nil, false, nil
}
