package library

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// Keep version rows separate so a pre-upgrade draft (including pictures)
// never has to be copied or rewritten. Zero denotes absence, one denotes
// unversioned legacy data. Slot zero is the single lyric recovery sheet.
const editVersionSchema = `
CREATE TABLE IF NOT EXISTS edit_versions(id INTEGER PRIMARY KEY, version INTEGER NOT NULL);
CREATE TRIGGER IF NOT EXISTS draft_version_i AFTER INSERT ON drafts BEGIN
 INSERT OR REPLACE INTO edit_versions VALUES(new.track_id,random()|3);
END;
CREATE TRIGGER IF NOT EXISTS draft_version_u AFTER UPDATE ON drafts BEGIN
 INSERT OR REPLACE INTO edit_versions VALUES(new.track_id,random()|3);
END;
CREATE TRIGGER IF NOT EXISTS draft_version_d AFTER DELETE ON drafts BEGIN
 DELETE FROM edit_versions WHERE id=old.track_id;
END;
CREATE TRIGGER IF NOT EXISTS sheet_version_i AFTER INSERT ON lyric_recovery BEGIN
 INSERT OR REPLACE INTO edit_versions VALUES(0,random()|3);
END;
CREATE TRIGGER IF NOT EXISTS sheet_version_u AFTER UPDATE ON lyric_recovery BEGIN
 INSERT OR REPLACE INTO edit_versions VALUES(0,random()|3);
END;
CREATE TRIGGER IF NOT EXISTS sheet_version_d AFTER DELETE ON lyric_recovery BEGIN
 DELETE FROM edit_versions WHERE id=0;
END;
CREATE VIEW IF NOT EXISTS current_edits AS
 SELECT track_id AS id,coalesce(v.version,1) AS version FROM drafts d LEFT JOIN edit_versions v ON v.id=d.track_id
 UNION ALL SELECT 0,coalesce(v.version,1) FROM lyric_recovery l LEFT JOIN edit_versions v ON v.id=0 WHERE l.single=1;
`

var ErrEditChanged = errors.New("另一窗口已更改草稿，请保留当前内容并重新核对")

// BeginEditing is called once per editor. It captures only identities, never
// the potentially large payload. The journal updates the view after commit.
func (s *Store) BeginEditing() (ids []int64, sheet bool, err error) {
	s.write.Lock()
	defer s.write.Unlock()
	s.edits = make(map[int64]int64)
	rows, err := s.db.Query("SELECT id,version FROM current_edits")
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, version int64
		if err = rows.Scan(&id, &version); err != nil {
			return nil, false, err
		}
		s.edits[id] = version
		if id != 0 {
			ids = append(ids, id)
		} else {
			sheet = true
		}
	}
	return ids, sheet, rows.Err()
}

const editQuery = "SELECT coalesce((SELECT version FROM current_edits WHERE id=?),0)"

func (s *Store) CheckEdit(ctx context.Context, id, expected int64) error {
	var current int64
	if err := s.db.QueryRowContext(ctx, editQuery, id).Scan(&current); err != nil {
		return err
	}
	if current != expected {
		return ErrEditChanged
	}
	return nil
}

func (s *Store) EditVersion(id int64) int64 {
	s.write.Lock()
	defer s.write.Unlock()
	return s.edits[id]
}

func readVersions(tx *sql.Tx, ids []int64) (map[int64]int64, error) {
	versions := make(map[int64]int64, len(ids))
	for chunk := range slices.Chunk(ids, 512) {
		rows, err := tx.Query("SELECT id,version FROM current_edits WHERE id IN " + idSet(chunk))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, v int64
			if err = rows.Scan(&id, &v); err != nil {
				rows.Close()
				return nil, err
			}
			versions[id] = v
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return versions, nil
}

// Compare in the same SQLite transaction as the mutation. An intervening
// WAL writer cannot silently upgrade a stale read transaction.
func (s *Store) checkEdits(tx *sql.Tx, ids []int64) error {
	if s.edits == nil {
		return nil
	}
	current, err := readVersions(tx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if current[id] != s.edits[id] {
			return ErrEditChanged
		}
	}
	return nil
}

func (s *Store) commitEdits(tx *sql.Tx, ids []int64) error {
	if s.edits == nil {
		return tx.Commit()
	}
	next, err := readVersions(tx, ids)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, id := range ids {
		if v := next[id]; v != 0 {
			s.edits[id] = v
		} else {
			delete(s.edits, id)
		}
	}
	return nil
}

func (s *Store) DiscardEdits() error {
	s.write.Lock()
	defer s.write.Unlock()
	if len(s.edits) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	drop, err := tx.Prepare("DELETE FROM drafts WHERE track_id=? AND coalesce((SELECT version FROM edit_versions WHERE id=track_id),1)=?")
	if err != nil {
		return err
	}
	defer drop.Close()
	for id, v := range s.edits {
		if id == 0 {
			_, err = tx.Exec("DELETE FROM lyric_recovery WHERE single=1 AND coalesce((SELECT version FROM edit_versions WHERE id=0),1)=?", v)
		} else {
			_, err = drop.Exec(id, v)
		}
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		clear(s.edits)
	}
	return err
}
