package echo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const AlbumPageSize = 50

type Album struct {
	ID, Title, Artist string
	Tracks, Local     int
	ExamplePath       string
}

var errAlbumIndex = errors.New("此曲库缺少 ECHO 专辑索引，请先用新版 ECHO 打开曲库")

func (c *Catalog) hasAlbums() bool {
	return c.tables["albums"] && c.tables["local_album_tracks"]
}

// Albums reads ECHO's curated releases, including manual merges and separate
// editions with identical display names. Only the current page needs paths.
func (c *Catalog) Albums(ctx context.Context, search string, page int) ([]Album, int, error) {
	if !c.hasAlbums() {
		return nil, 0, errAlbumIndex
	}
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	where := ""
	var args []any
	if search = strings.TrimSpace(search); search != "" {
		where = " WHERE instr(lower(title),lower(?1)) OR instr(lower(artist),lower(?1))"
		args = append(args, search)
	}
	var total int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM albums"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if total == 0 || page < 0 || page > (total-1)/AlbumPageSize {
		return nil, total, nil
	}
	// Match the native album_sort_title index when sort keys are available.
	order := "title COLLATE NOCASE,artist COLLATE NOCASE,id"
	var keys int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('albums') WHERE name IN ('title_key','artist_key')").Scan(&keys); err != nil {
		return nil, 0, err
	}
	if keys == 2 {
		order = "coalesce(title_key,title) COLLATE NOCASE,title COLLATE NOCASE,coalesce(artist_key,artist) COLLATE NOCASE,artist COLLATE NOCASE,id"
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,title,artist,item_count FROM albums"+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(args, AlbumPageSize, page*AlbumPageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var albums []Album
	for rows.Next() {
		var a Album
		if err := rows.Scan(&a.ID, &a.Title, &a.Artist, &a.Tracks); err != nil {
			return nil, 0, err
		}
		albums = append(albums, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := c.albumPaths(ctx, tx, albums); err != nil {
		return nil, 0, err
	}
	return albums, total, nil
}

func (c *Catalog) albumPaths(ctx context.Context, tx *sql.Tx, albums []Album) error {
	if len(albums) == 0 {
		return nil
	}
	ids := make([]any, len(albums))
	byID := make(map[string]*Album, len(albums))
	for i := range albums {
		a := &albums[i]
		ids[i], byID[a.ID] = a.ID, a
	}
	remote, cue, hidden := c.statusColumns()
	// Drive the join from the page of memberships, never the entire track index.
	query := "SELECT m.album_id,coalesce(t.path,'')," + remote + "," + cue + "," + hidden + "," + c.gameFlag() +
		" FROM local_album_tracks m CROSS JOIN tracks t ON t.id=m.track_id WHERE m.album_id IN (" + strings.Repeat("?,", len(ids)-1) + "?)"
	rows, err := tx.QueryContext(ctx, query, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var stats Stats
	for rows.Next() {
		var id, raw string
		var online, virtual, unavailable, game bool
		if err := rows.Scan(&id, &raw, &online, &virtual, &unavailable, &game); err != nil {
			return err
		}
		if path := stats.importPath(raw, online, virtual, unavailable, game); path != "" {
			a := byID[id]
			if a == nil {
				return errAlbumIndex
			}
			a.Local++
			if a.ExamplePath == "" {
				a.ExamplePath = path
			}
		}
	}
	return rows.Err()
}
