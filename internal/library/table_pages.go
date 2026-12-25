package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"path/filepath"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

// SQLite gives this connection a private, automatically deleted file. Keep
// the selection index and all pending lyric diffs out of the Go heap.
type TablePreview struct {
	db                   *sql.DB
	Tracks, Fields, Rows int
}
type TableDiff struct {
	Name          string
	Before, After media.Tags
}

func newTablePreview(ctx context.Context) (*TablePreview, error) {
	db, err := sql.Open("sqlite3", "")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `PRAGMA cache_size=-2048;
 CREATE TABLE picked(kind INT, name TEXT, id INT, used INT, PRIMARY KEY(kind,name)) WITHOUT ROWID;
 CREATE TABLE seen(id INTEGER PRIMARY KEY);
 CREATE TABLE changes(seq INTEGER PRIMARY KEY, track_id INTEGER UNIQUE, name TEXT, size INT, modified INT, revision TEXT, before BLOB, fields BLOB);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &TablePreview{db: db}, nil
}
func (p *TablePreview) Close() { _ = p.db.Close() }

func (s *Store) indexPicked(ctx context.Context, tx *sql.Tx, ids iter.Seq[int64], visit func(Target, bool) error) error {
	put, e := tx.PrepareContext(ctx, `INSERT INTO picked VALUES(?,?,?,?) ON CONFLICT(kind,name) DO UPDATE SET
 id=CASE WHEN id=excluded.id THEN id ELSE 0 END, used=used OR excluded.used`)
	if e != nil {
		return e
	}
	defer put.Close()
	for chunk := range blocks(ids, echo.MaxRows) {
		if e = ctx.Err(); e != nil {
			return e
		}
		tg, err := s.Targets(ctx, chunk)
		if err != nil {
			return err
		}
		dirty := make(map[int64]bool)
		if visit != nil {
			rr, err := s.db.QueryContext(ctx, "SELECT track_id FROM drafts WHERE track_id IN "+idSet(chunk))
			if err != nil {
				return err
			}
			for rr.Next() {
				var id int64
				if err = rr.Scan(&id); err != nil {
					rr.Close()
					return err
				}
				dirty[id] = true
			}
			if err = rr.Err(); err != nil {
				rr.Close()
				return err
			}
			rr.Close()
		}
		for _, t := range tg {
			if e = ctx.Err(); e != nil {
				return e
			}
			if _, e = put.Exec(0, filepath.Base(t.Track.Path), t.Track.ID, len(t.Refs) == 0); e != nil {
				return e
			}
			for j, r := range t.Refs {
				if _, e = put.Exec(1, r.ID, t.Track.ID, j == 0); e != nil {
					return e
				}
			}
			if visit != nil {
				if e = visit(t, dirty[t.Track.ID]); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

// Emit writes to staging files. Publish only after this call succeeds, since
// duplicate names and IDs can span pages.
func (s *Store) ExportSheets(ctx context.Context, ids iter.Seq[int64], withLyrics bool, emit func([]byte) error) error {
	p, e := newTablePreview(ctx)
	if e != nil {
		return e
	}
	defer p.Close()
	tx, e := p.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	ctx, closeEcho := EchoSession(ctx)
	defer closeEcho()
	out := echo.TableWriter{Lyrics: withLyrics, Emit: emit}
	source := ""
	e = s.indexPicked(ctx, tx, ids, func(t Target, dirty bool) error {
		var c TableChange
		if dirty {
			var err error
			c, err = s.readDraft(ctx, t.Track.ID, false)
			if err != nil {
				return err
			}
		}
		row, err := s.exportRow(ctx, t, c, &source)
		if err != nil {
			return err
		}
		// The exchange format has a single main lyric cell. Import preserves
		// all additional values in the file.
		if len(row.Tags["LYRICS"]) > 1 {
			row.Tags["LYRICS"] = row.Tags["LYRICS"][:1]
		}
		p.Rows++
		return out.Append(row)
	})
	if e != nil {
		return e
	}
	if p.Rows == 0 {
		return errors.New("请先选择曲目")
	}
	var name string
	e = tx.QueryRowContext(ctx, "SELECT name FROM picked WHERE id=0 AND used=1 LIMIT 1").Scan(&name)
	if e == nil {
		return fmt.Errorf("所选曲目中有重复的标识或文件名 · %s", name)
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	return out.Flush()
}
func (s *Store) PreviewTables(ctx context.Context, ids iter.Seq[int64], paths []string) (*TablePreview, error) {
	p, e := newTablePreview(ctx)
	if e != nil {
		return nil, e
	}
	done := false
	defer func() {
		if !done {
			p.Close()
		}
	}()
	tx, e := p.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if e = s.indexPicked(ctx, tx, ids, nil); e != nil {
		return nil, e
	}
	ctx, closeEcho := EchoSession(ctx)
	defer closeEcho()
	for _, path := range paths {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		rows, err := echo.ReadTable(path)
		if err == nil {
			err = s.stageSheet(ctx, p, tx, rows)
		}
		if err != nil {
			return nil, fmt.Errorf("%s · %w", filepath.Base(path), err)
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	done = true
	return p, nil
}

func (s *Store) stageSheet(ctx context.Context, p *TablePreview, tx *sql.Tx, rows []echo.TableRow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		kind, name := 0, row.Filename
		if row.ID != "" {
			kind, name = 1, row.ID
		}
		e := tx.QueryRowContext(ctx, "SELECT id FROM picked WHERE kind=? AND name=?", kind, name).Scan(&ids[i])
		if errors.Is(e, sql.ErrNoRows) {
			return fmt.Errorf("第 %d 行在所选曲目中没有匹配 · %s", i+2, name)
		}
		if e != nil {
			return e
		}
		if ids[i] == 0 {
			return fmt.Errorf("第 %d 行在所选曲目中不唯一 · %s", i+2, name)
		}
		added, e := tx.ExecContext(ctx, "INSERT OR IGNORE INTO seen VALUES(?)", ids[i])
		if e != nil {
			return e
		}
		if n, err := added.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fmt.Errorf("第 %d 行重复指向同一文件 · %s", i+2, name)
		}
	}
	targets, e := s.Targets(ctx, ids)
	if e != nil {
		return e
	}
	matches, e := MatchTable(rows, targets)
	if e != nil {
		return e
	}
	for i, t := range matches {
		p.Rows++
		c, old, err := s.planRow(ctx, t, rows[i])
		if err != nil {
			return fmt.Errorf("第 %d 行 · %w", i+2, err)
		}
		if c.Patch.Empty() {
			continue
		}
		var conflict bool
		if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM drafts WHERE track_id=?)", c.ID).Scan(&conflict); err != nil {
			return err
		}
		if conflict {
			return fmt.Errorf("第 %d 行 · %s 已有草稿，请先保存或撤销", i+2, filepath.Base(t.Track.Path))
		}
		before, err := json.Marshal(old)
		if err != nil {
			return err
		}
		fields, err := json.Marshal(c.Patch.Tags)
		if err != nil {
			return err
		}
		p.Tracks++
		p.Fields += len(c.Patch.Tags)
		_, err = tx.ExecContext(ctx, "INSERT INTO changes VALUES(?,?,?,?,?,?,?,?)", p.Tracks, c.ID, filepath.Base(t.Track.Path), c.Stamp.Size, c.Stamp.Modified, c.Revision, before, fields)
		if err != nil {
			return err
		}
	}
	return nil
}
func (p *TablePreview) Diff(ctx context.Context, seq int) (TableDiff, error) {
	var d TableDiff
	var before, after []byte
	err := p.db.QueryRowContext(ctx, "SELECT name,before,fields FROM changes WHERE seq=?", seq).Scan(&d.Name, &before, &after)
	if err == nil {
		err = json.Unmarshal(before, &d.Before)
	}
	if err == nil {
		err = json.Unmarshal(after, &d.After)
	}
	return d, err
}

// Import only confirmed changes, atomically and without touching the audio.
// A new draft or a deleted track invalidates the whole preview.
func (s *Store) ImportPreview(ctx context.Context, p *TablePreview) ([]int64, error) {
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	put, e := tx.PrepareContext(ctx, "INSERT INTO drafts(track_id,size,modified,revision,fields,has_art) VALUES(?,?,?,?,?,0)")
	if e != nil {
		return nil, e
	}
	defer put.Close()
	rr, e := p.db.QueryContext(ctx, "SELECT track_id,size,modified,revision,fields FROM changes ORDER BY seq")
	if e != nil {
		return nil, e
	}
	defer rr.Close()
	ids := make([]int64, 0, p.Tracks)
	for rr.Next() {
		var id, size, modified int64
		var rev string
		var data []byte
		if e = rr.Scan(&id, &size, &modified, &rev, &data); e != nil {
			return nil, e
		}
		if _, e = put.ExecContext(ctx, id, size, modified, rev, data); e != nil {
			return nil, fmt.Errorf("草稿或曲库有变化，请重新预览 · %w", e)
		}
		ids = append(ids, id)
	}
	if e = rr.Err(); e != nil {
		return nil, e
	}
	if len(ids) != p.Tracks || len(ids) == 0 {
		return nil, errors.New("预览已失效")
	}
	return ids, s.commitEdits(tx, ids)
}
