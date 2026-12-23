package library

import (
	"context"
	"database/sql"
	"fmt"
)

// Only use a range when every ID is present in order. Sparse, duplicate
// and arbitrary sorts use a bound list, keeping SQL text stable per page.
func (s *Store) pageRows(ctx context.Context, columns string, ids []int64) (*sql.Rows, error) {
	if len(ids) == 0 || len(ids) > 1024 {
		return nil, fmt.Errorf("曲库分页大小无效")
	}
	first, last := ids[0], ids[len(ids)-1]
	lo, hi := min(first, last), max(first, last)
	if hi-lo == int64(len(ids)-1) {
		step := int64(1)
		if first > last {
			step = -1
		}
		i := 1
		for i < len(ids) && ids[i] == ids[i-1]+step {
			i++
		}
		if i == len(ids) {
			return s.db.QueryContext(ctx, "SELECT "+columns+" FROM tracks WHERE id BETWEEN ? AND ?", lo, hi)
		}
	}
	return s.db.QueryContext(ctx, "SELECT "+columns+" FROM tracks WHERE id IN (SELECT value FROM json_each(?))", idList(ids, '[', ']'))
}

// A recheck only needs the on-disk identity, even for tracks with long
// metadata. Release the read connection before waiting on file workers.
func (s *Store) recheckPage(ctx context.Context, ids []int64) (map[int64]candidate, error) {
	rows, err := s.pageRows(ctx, "id,path,size,modified,format='DSF'", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := make(map[int64]candidate, len(ids))
	item := candidate{listed: true}
	for rows.Next() {
		if err := rows.Scan(&item.id, &item.path, &item.stamp.Size, &item.stamp.Modified, &item.nativeDSF); err != nil {
			return nil, err
		}
		page[item.id] = item
	}
	return page, rows.Err()
}
