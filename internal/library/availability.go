package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"

	"meikotag/internal/media"
)

func fileKeyArg(key string) any {
	if key == "" {
		return nil
	}
	return []byte(key)
}

// Only mark files explicitly reported absent. Access errors and unplugged
// directories never justify silently deleting a record or its drafts.
type seenFiles map[int64]*[64]uint64

func (s seenFiles) mark(id int64) {
	if s == nil || id == 0 {
		return
	}
	p := s[id>>12]
	if p == nil {
		p = new([64]uint64)
		s[id>>12] = p
	}
	p[(id>>6)&63] |= 1 << (id & 63)
}
func (s seenFiles) has(id int64) bool {
	p := s[id>>12]
	return p != nil && p[(id>>6)&63]&(1<<(id&63)) != 0
}
func (s *Store) MarkMissing(ctx context.Context, ids []int64, missing bool) error {
	if len(ids) == 0 {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	query := "DELETE FROM unavailable WHERE track_id IN " + idSet(ids)
	if missing {
		query = "INSERT OR IGNORE INTO unavailable SELECT id FROM tracks WHERE id IN " + idSet(ids)
	}
	_, e := s.db.ExecContext(ctx, query)
	return e
}

// Reconcile the path index for folders that completed traversal. Only paths
// not encountered during enumeration need an extra file-system lookup.
func (s *Store) reconcile(ctx context.Context, paths []string, seen seenFiles) (int, error) {
	if seen == nil {
		return 0, nil
	}
	changed := 0
	for _, path := range paths {
		abs, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		fi, err := os.Lstat(abs)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		where, args := descendantPaths(abs)
		rows, err := s.db.QueryContext(ctx, "SELECT id FROM tracks WHERE "+where, args...)
		if err != nil {
			return changed, err
		}
		batch := make([]int64, 0, 256)
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			page, err := s.Page(ctx, batch)
			if err != nil {
				return err
			}
			batch = batch[:0]
			for id, t := range page {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if _, err := os.Lstat(t.Path); errors.Is(err, os.ErrNotExist) {
					batch = append(batch, id)
				}
			}
			changed += len(batch)
			if e := s.MarkMissing(ctx, batch, true); e != nil {
				return e
			}
			batch = batch[:0]
			return nil
		}
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				break
			}
			if !seen.has(id) {
				batch = append(batch, id)
				if len(batch) == cap(batch) {
					if err = flush(); err != nil {
						break
					}
				}
			}
		}
		rows.Close()
		if err != nil {
			return changed, err
		}
		if e := rows.Err(); e != nil {
			return changed, e
		}
		if e := flush(); e != nil {
			return changed, e
		}
	}
	// Presence is sparse in this table, even for very large libraries.
	rows, e := s.db.QueryContext(ctx, "SELECT track_id FROM unavailable")
	if e != nil {
		return changed, e
	}
	defer rows.Close()
	restored := make([]int64, 0, 256)
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			return changed, e
		}
		if seen.has(id) {
			restored = append(restored, id)
		}
		if len(restored) == cap(restored) {
			if e = s.MarkMissing(ctx, restored, false); e != nil {
				return changed, e
			}
			restored = restored[:0]
		}
	}
	if e = rows.Err(); e != nil {
		return changed, e
	}
	return changed, s.MarkMissing(ctx, restored, false)
}

// A missing old path must be the sole match on this volume. Never guess
// from a shared filename, title, timestamp, or identical audio duration.
func (s *Store) followMove(ctx context.Context, t *media.Summary) (bool, error) {
	if t.FileKey == "" || t.ID != 0 {
		return false, nil
	}
	rows, e := s.db.QueryContext(ctx, "SELECT id,path FROM tracks WHERE file_key=? AND size=? AND modified=? LIMIT 2", []byte(t.FileKey), t.Size, t.Modified)
	if e != nil {
		return false, e
	}
	var id int64
	var path string
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	if err := rows.Scan(&id, &path); err != nil {
		return false, err
	}
	if rows.Next() || path == t.Path {
		return false, nil
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	rows.Close()
	if previous, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		// Case-insensitive or normalization-insensitive volumes can return
		// two spellings for a single file. Keep the indexed spelling and
		// its draft, only after verifying both live identities. FileKey is
		// absent for multiply-linked files, which must remain independent.
		if err == nil && previous.Mode().IsRegular() {
			if now, e := os.Lstat(t.Path); e == nil && now.Mode().IsRegular() && os.SameFile(previous, now) {
				t.Path = path
				t.ID = id
			}
		}
		return false, nil
	}
	// A moved image without its companion must not silently hide an
	// independently edited sidecar still at the original path.
	if media.MayHaveCompanion(path) {
		if _, err := os.Lstat(media.TagPath(path)); !errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
	}
	if e = s.Relink(ctx, id, path, *t, true); e != nil {
		return false, e
	}
	t.ID = id
	return true, nil
}

// Relink updates only the local index. ECHO links retain their original raw
// paths and continue to guard writes until their source is re-imported.
func (s *Store) Relink(ctx context.Context, id int64, old string, t media.Summary, automatic bool) error {
	if !filepath.IsAbs(t.Path) || !media.Supported(t.Path) || old == t.Path {
		return errors.New("请选择新的本地音频")
	}
	if _, e := os.Lstat(old); !errors.Is(e, os.ErrNotExist) {
		return errors.New("原文件仍在或路径无法确认，已保留原关联")
	}
	if now, e := media.FileStamp(t.Path); e != nil || now != t.Stamp {
		return media.ErrChanged
	}
	hide := false
	if !automatic {
		var folders media.RhythmFolders
		if err := folders.Check(ctx, filepath.Dir(t.Path)); errors.Is(err, media.ErrRhythmGame) {
			hide = true
		} else if err != nil {
			return err
		}
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var other int64
	if e := tx.QueryRowContext(ctx, "SELECT id FROM tracks WHERE path=?", t.Path).Scan(&other); e == nil && other != id {
		return errors.New("目标已在曲库，请核对两条记录后仅移除失效的索引")
	} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	guard := ""
	args := []any{t.Path, t.Size, t.Modified, t.Title, t.Artist, t.Album, t.Format, t.Millis, t.HasLyrics, t.HasCover, t.Rate, t.Bits, t.Kbps, fileKeyArg(t.FileKey), id, old}
	if automatic {
		guard = " AND file_key=? AND size=? AND modified=?"
		args = append(args, []byte(t.FileKey), t.Size, t.Modified)
	}
	if e = tx.QueryRowContext(ctx, `UPDATE tracks SET path=?,size=?,modified=?,title=?,artist=?,album=?,format=?,ms=?,lyrics=?,cover=?,rate=?,bits=?,kbps=?,file_key=? WHERE id=? AND path=?`+guard+" RETURNING echo_title", args...).Scan(&t.LibraryTitle); e != nil {
		return fmt.Errorf("无法重新关联文件 · %w", e)
	}
	t.ID = id
	if e = recordCompanion(tx, t); e != nil {
		return e
	}
	if s.fts {
		if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO names(rowid,words) VALUES(?,?)", id, document(t)); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM unavailable WHERE track_id=?", id); e != nil {
		return e
	}
	visibility := "DELETE FROM rhythm_hidden WHERE track_id=?"
	if hide {
		visibility = "INSERT OR IGNORE INTO rhythm_hidden VALUES(?)"
	}
	if _, e = tx.ExecContext(ctx, visibility, id); e != nil {
		return e
	}
	if !automatic {
		if _, e = tx.ExecContext(ctx, "DELETE FROM completions WHERE track_id=?", id); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "UPDATE job_items SET track_id=NULL WHERE track_id=? AND state IN (0,3)", id); e != nil {
			return e
		}
	}
	return tx.Commit()
}

// Show what disappears from this index before confirming a removal.
func (s *Store) RemovalImpact(ctx context.Context, ids iter.Seq[int64]) (linked, backups int, err error) {
	for chunk := range blocks(ids, 512) {
		var l, b int
		q := "SELECT coalesce(sum(EXISTS(SELECT 1 FROM echo_links WHERE track_id=t.id)),0),coalesce(sum(EXISTS(SELECT 1 FROM history WHERE path=t.path)),0) FROM tracks t WHERE t.id IN " + idSet(chunk)
		if err = s.db.QueryRowContext(ctx, q).Scan(&l, &b); err != nil {
			return
		}
		linked += l
		backups += b
	}
	return
}
func (s *Store) IsMissing(ctx context.Context, id int64) bool {
	var v bool
	return s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM unavailable WHERE track_id=?)", id).Scan(&v) == nil && v
}
