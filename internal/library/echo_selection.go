package library

import (
	"context"
	"errors"
	"iter"
	"path/filepath"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

type echoCandidate struct {
	id          int64
	path        string
	before, ref echo.Ref
}

// LinkEchoSelection resolves a bounded page before yielding to the decoder.
// Analysis may add a missing link but only an explicit relink may change an ID.
func (s *Store) LinkEchoSelection(ctx context.Context, source string, ids []int64, relink bool) iter.Seq2[echo.Ref, error] {
	return func(yield func(echo.Ref, error) bool) {
		c, err := echo.Open(echo.Source{Path: source})
		if err != nil {
			yield(echo.Ref{}, err)
			return
		}
		defer c.Close()
		var folders media.RhythmFolders
		for rest := ids; len(rest) > 0; {
			page := rest[:min(128, len(rest))]
			rest = rest[len(page):]
			refs, e := s.linkPage(ctx, c, page, relink, &folders)
			if e != nil {
				yield(echo.Ref{}, e)
				return
			}
			for _, id := range page {
				if !yield(refs[id].ref, nil) {
					return
				}
			}
		}
	}
}

func (s *Store) linkPage(ctx context.Context, c *echo.Catalog, ids []int64, relink bool, folders *media.RhythmFolders) (map[int64]echoCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.path,coalesce(l.echo_id,''),coalesce(l.raw_path,'')
 FROM tracks t LEFT JOIN echo_links l ON l.track_id=t.id AND l.source=?
 WHERE t.id IN (SELECT value FROM json_each(?))`, c.Path, idList(ids, '[', ']'))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := make(map[int64]echoCandidate, len(ids))
	for rows.Next() {
		var item echoCandidate
		if err = rows.Scan(&item.id, &item.path, &item.before.ID, &item.before.RawPath); err != nil {
			return nil, err
		}
		item.before.Source = c.Path
		refs[item.id] = item
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	var changed []echoCandidate
	for id, item := range refs {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if item.before.ID != "" && !relink {
			if filepath.Clean(echo.Canonical(item.before.RawPath)) == item.path {
				item.ref = item.before
			}
		} else {
			item.ref, err = c.MatchLocal(ctx, item.path)
			if err != nil {
				return nil, err
			}
			if item.ref.ID != "" {
				if err = folders.Check(ctx, filepath.Dir(item.path)); err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					continue
				}
				if item.ref != item.before {
					changed = append(changed, item)
				}
			}
		}
		refs[id] = item
	}
	if len(changed) > 0 {
		err = s.commitLinks(ctx, changed)
	}
	return refs, err
}

// Never overwrite an import that changed after lookup. Relinking leaves
// the previous import batch, local tags, drafts and backup records alone.
func (s *Store) commitLinks(ctx context.Context, items []echoCandidate) error {
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO echo_links(track_id,source,echo_id,raw_path,batch)
 SELECT id,?1,?2,?3,'linked' FROM tracks WHERE id=?4 AND path=?5 COLLATE BINARY
 AND (?6='' OR EXISTS(SELECT 1 FROM echo_links WHERE track_id=?4 AND source=?1 AND echo_id=?6 AND raw_path=?7))
 ON CONFLICT(track_id,source) DO UPDATE SET echo_id=excluded.echo_id,raw_path=excluded.raw_path
 WHERE echo_links.echo_id=?6 AND echo_links.raw_path=?7`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range items {
		r, e := stmt.ExecContext(ctx, item.ref.Source, item.ref.ID, item.ref.RawPath, item.id, item.path, item.before.ID, item.before.RawPath)
		if e != nil {
			return e
		}
		if n, e := r.RowsAffected(); e != nil || n != 1 {
			return errors.New("曲目或 ECHO 关联已变化，请重新选择")
		}
	}
	return tx.Commit()
}
