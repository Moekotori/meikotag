package library

import (
	"context"
	"iter"
	"path/filepath"

	"meikotag/internal/echo"
)

// EchoSelection resolves only links to the explicitly selected source. Close
// each page before handing any work to the decoder.
func (s *Store) EchoSelection(ctx context.Context, source string, ids []int64) iter.Seq2[echo.Ref, error] {
	return func(yield func(echo.Ref, error) bool) {
		for ids := ids; len(ids) > 0; {
			page := ids[:min(256, len(ids))]
			ids = ids[len(page):]
			rows, err := s.db.QueryContext(ctx, "SELECT t.id,t.path,l.echo_id,l.raw_path FROM tracks t JOIN echo_links l ON l.track_id=t.id WHERE l.source=? AND t.id IN (SELECT value FROM json_each(?))", source, idList(page, '[', ']'))
			if err != nil {
				yield(echo.Ref{}, err)
				return
			}
			refs := make(map[int64]echo.Ref, len(page))
			for rows.Next() {
				var id int64
				var path string
				ref := echo.Ref{Source: source}
				if err = rows.Scan(&id, &path, &ref.ID, &ref.RawPath); err != nil {
					rows.Close()
					yield(echo.Ref{}, err)
					return
				}
				if filepath.Clean(echo.Canonical(ref.RawPath)) == path {
					refs[id] = ref
				}
			}
			if err = rows.Err(); err != nil {
				yield(echo.Ref{}, err)
				return
			}
			for _, id := range page {
				if !yield(refs[id], nil) {
					return
				}
			}
		}
	}
}
