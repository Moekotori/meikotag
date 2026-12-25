package echo

import (
	"context"
	"errors"
	"iter"
	"slices"
)

type portraitTarget struct {
	track               int64
	path, key, id, name string
}

type portraitQuery struct {
	*Catalog
	sql  string
	args []any
}

// Use the credits already split, merged and corrected by ECHO. Never split a
// display string here. Keep the indexed (track_id, artist_key) cursor even for
// duets that span two pages.
func (c *Catalog) portraitQuery(scope Scope) (portraitQuery, error) {
	if !c.tables["artists"] || !c.tables["local_artist_credits"] {
		return portraitQuery{}, errors.New("此曲库缺少艺术家索引，请先更新 ECHO 并打开曲库")
	}
	filter, args, err := c.constraint(scope)
	if err != nil {
		return portraitQuery{}, err
	}
	remote, cue, hidden := c.statusColumns()
	q := `SELECT t.id,t.path,cr.artist_key,a.id,a.title
 FROM tracks t CROSS JOIN local_artist_credits cr ON cr.track_id=t.id
 JOIN artists a ON a.artist_key=cr.artist_key
 WHERE (cr.track_credit OR cr.primary_credit) AND a.item_count>0
 AND (` + filter + `) AND NOT (` + remote + ` OR ` + cue + ` OR ` + hidden + ` OR ` + c.gameFlag() + `)`
	return portraitQuery{c, q, slices.Clip(args)}, nil
}

func (q portraitQuery) page(ctx context.Context, after portraitTarget, only Ref) ([]portraitTarget, error) {
	query := q.sql
	args := q.args
	if only.ID != "" {
		query += " AND t.id=? AND t.path=? COLLATE BINARY"
		args = append(args, only.ID, only.RawPath)
	}
	if after.key != "" {
		query += " AND t.id>=? AND (t.id,cr.artist_key)>(?,?)"
		args = append(args, after.track, after.track, after.key)
	}
	rows, err := q.db.QueryContext(ctx, query+" AND cr.artist_key<>'' ORDER BY t.id,cr.artist_key LIMIT 128", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var page []portraitTarget
	for rows.Next() {
		var t portraitTarget
		if err := rows.Scan(&t.track, &t.path, &t.key, &t.id, &t.name); err != nil {
			return nil, err
		}
		page = append(page, t)
	}
	return page, rows.Err()
}

func (q portraitQuery) visit(ctx context.Context, paths iter.Seq2[string, error], visit func(portraitTarget) error) error {
	seen := make(map[string]struct{})
	walk := func(only Ref) error {
		var after portraitTarget
		for {
			page, err := q.page(ctx, after, only)
			if err != nil {
				return err
			}
			for _, t := range page {
				if err := ctx.Err(); err != nil {
					return err
				}
				if _, ok := seen[t.id]; ok {
					continue
				}
				var stats Stats
				if stats.importPath(t.path, false, false, false, false) == "" {
					continue
				}
				seen[t.id] = struct{}{}
				if err := visit(t); err != nil {
					return err
				}
			}
			if len(page) < 128 {
				return nil
			}
			after = page[len(page)-1]
		}
	}
	if paths == nil {
		return walk(Ref{})
	}
	for path, err := range paths {
		if err != nil {
			return err
		}
		ref, err := q.MatchLocal(ctx, path)
		if err != nil {
			return err
		}
		if ref.ID != "" {
			if err := walk(ref); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func (q portraitQuery) current(ctx context.Context, t portraitTarget) (bool, error) {
	var ok bool
	err := q.db.QueryRowContext(ctx, "SELECT EXISTS("+q.sql+`
 AND t.id=? AND t.path=? COLLATE BINARY AND cr.artist_key=? AND a.id=? AND a.title=? COLLATE BINARY
 AND NOT EXISTS(SELECT 1 FROM artists other WHERE other.title=a.title COLLATE NOCASE
 AND other.item_count>0 AND other.id<>a.id))`, append(q.args, t.track, t.path, t.key, t.id, t.name)...).Scan(&ok)
	return ok, err
}
