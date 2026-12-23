package echo

import (
	"context"
	"path/filepath"
)

// GamePaths supplies legacy indexes with the same game flag as Stream.
// Only read names from the catalog. Never open the listed media files.
func (c *Catalog) GamePaths(ctx context.Context, emit func([]string) error) error {
	if !c.columns["scan_game"] {
		return nil
	}
	rows, err := c.db.QueryContext(ctx, "SELECT t.path FROM tracks t WHERE t.path IS NOT NULL AND "+c.gameFlag())
	if err != nil {
		return err
	}
	defer rows.Close()
	batch := make([]string, 0, 384)
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		batch = append(batch, filepath.Clean(Canonical(path)))
		if len(batch) == cap(batch) {
			if err := emit(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		return emit(batch)
	}
	return nil
}
