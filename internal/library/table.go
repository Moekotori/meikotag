package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

type TableChange struct {
	ID       int64
	Stamp    media.Stamp
	Revision string
	Patch    media.Patch
}
type Target struct {
	Track media.Summary
	Refs  []echo.Ref
}

func (s *Store) Targets(ctx context.Context, ids []int64) ([]Target, error) {
	if len(ids) == 0 || len(ids) > echo.MaxRows {
		return nil, errors.New("请选择 1 至 200 首曲目，符合 ECHO 单份表格上限")
	}
	page, e := s.Page(ctx, ids)
	if e != nil {
		return nil, e
	}
	out := make([]Target, 0, len(ids))
	for _, id := range ids {
		track, ok := page[id]
		if !ok {
			return nil, errors.New("曲目已移除")
		}
		refs, e := s.EchoRefs(ctx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, Target{track, refs})
	}
	return out, nil
}

// A spreadsheet cannot supply a disk path. Resolve only the files explicitly
// selected by the user; never fall back to a filename on an ID mismatch.
func MatchTable(rows []echo.TableRow, targets []Target) ([]Target, error) {
	seen := map[int64]bool{}
	out := make([]Target, 0, len(rows))
	for i, row := range rows {
		var found *Target
		for j := range targets {
			t := &targets[j]
			name := filepath.Base(t.Track.Path)
			ok := row.Filename != "" && name == row.Filename
			if row.ID != "" {
				ok = false
				for _, r := range t.Refs {
					if r.ID == row.ID {
						ok = true
						break
					}
				}
			}
			if !ok {
				continue
			}
			if found != nil {
				return nil, fmt.Errorf("第 %d 行在所选曲目中不唯一", i+2)
			}
			found = t
		}
		if found == nil {
			return nil, fmt.Errorf("第 %d 行在所选曲目中没有匹配 · %s", i+2, row.Filename)
		}
		if row.Filename != "" && filepath.Base(found.Track.Path) != row.Filename {
			return nil, fmt.Errorf("第 %d 行的 trackId 与文件名不一致", i+2)
		}
		if seen[found.Track.ID] {
			return nil, fmt.Errorf("第 %d 行重复指向同一文件", i+2)
		}
		seen[found.Track.ID] = true
		out = append(out, *found)
	}
	return out, nil
}

func (s *Store) StageTable(ctx context.Context, targets []Target, rows []echo.TableRow) ([]TableChange, error) {
	matches, e := MatchTable(rows, targets)
	if e != nil {
		return nil, e
	}
	var changes []TableChange
	for i, t := range matches {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(t.Refs) > 0 {
			if err := s.CheckEcho(ctx, t.Track.ID, t.Track.Path); err != nil {
				return nil, err
			}
		}
		r, err := media.Read(t.Track.Path)
		if err != nil {
			return nil, err
		}
		p := rows[i].Patch(r)
		if err = p.Validate(); err != nil {
			return nil, err
		}
		if !p.Empty() {
			changes = append(changes, TableChange{ID: t.Track.ID, Stamp: r.Stamp, Revision: r.Revision, Patch: p})
		}
	}
	return changes, nil
}
func (s *Store) ExportTable(ctx context.Context, tg []Target, drafts map[int64]TableChange, withLyrics bool) ([]byte, error) {
	var data []echo.TableRow
	var source string
	for _, t := range tg {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r, err := media.Read(t.Track.Path)
		if err != nil {
			return nil, err
		}
		tags := r.Tags.Copy()
		if p, ok := drafts[t.Track.ID]; ok {
			if p.Stamp != r.Stamp || (p.Revision != "" && p.Revision != r.Revision) {
				return nil, media.ErrChanged
			}
			for k, v := range p.Patch.Tags {
				tags[k] = v
			}
		}
		item := echo.TableRow{Filename: filepath.Base(t.Track.Path), Tags: tags}
		if len(t.Refs) > 0 {
			ref := t.Refs[0]
			if source == "" {
				source = ref.Source
			}
			if !strings.EqualFold(source, ref.Source) {
				return nil, errors.New("请分开导出不同 ECHO 曲库的曲目")
			}
			if err = s.CheckEcho(ctx, t.Track.ID, t.Track.Path); err != nil {
				return nil, err
			}
			item.ID = ref.ID
		}
		data = append(data, item)
	}
	if _, err := MatchTable(data, tg); err != nil {
		return nil, err
	}
	return echo.EncodeTable(data, withLyrics)
}
