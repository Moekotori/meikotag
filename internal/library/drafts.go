package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Separate from the scan index. Only explicitly edited fields are stored.
// Large cover replacements stay on disk until this song is opened or saved.
const draftSchema = `
CREATE TABLE IF NOT EXISTS drafts(
 track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
 size INTEGER NOT NULL, modified INTEGER NOT NULL, revision TEXT NOT NULL,
 fields BLOB NOT NULL,has_art INTEGER NOT NULL, art BLOB);
CREATE TABLE IF NOT EXISTS draft_galleries(
 track_id INTEGER PRIMARY KEY REFERENCES drafts(track_id) ON DELETE CASCADE, pictures BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS draft_picture_bases(
 track_id INTEGER PRIMARY KEY REFERENCES draft_galleries(track_id) ON DELETE CASCADE,base TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS draft_profiles(
 track_id INTEGER PRIMARY KEY REFERENCES drafts(track_id) ON DELETE CASCADE,profile TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS lyric_recovery(
 single INTEGER PRIMARY KEY, track_id INTEGER NOT NULL, path TEXT NOT NULL, revision TEXT NOT NULL, data BLOB NOT NULL);
`

type Recovery struct {
	TrackID        int64
	Path, Revision string
	Data           []byte
}

func (s *Store) DraftIDs() ([]int64, error) {
	rows, e := s.db.Query("SELECT track_id FROM drafts")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if e := rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *Store) ReadDraft(ctx context.Context, id int64) (TableChange, error) {
	return s.readDraft(ctx, id, true)
}

// Table exports need all text (including lyrics), but no image payloads.
func (s *Store) readDraft(ctx context.Context, id int64, art bool) (TableChange, error) {
	d := TableChange{ID: id}
	columns := "has_art,art,g.pictures"
	if !art {
		columns = "0,NULL,NULL"
	}
	var raw, gallery []byte
	var version int64
	var base string
	e := s.db.QueryRowContext(ctx, "SELECT size,modified,revision,fields,"+columns+",coalesce(p.profile,''),coalesce(v.version,1),coalesce(b.base,'') FROM drafts d LEFT JOIN draft_picture_bases b USING(track_id) LEFT JOIN edit_versions v ON d.track_id=v.id LEFT JOIN draft_galleries g USING(track_id) LEFT JOIN draft_profiles p USING(track_id) WHERE d.track_id=?", id).Scan(&d.Stamp.Size, &d.Stamp.Modified, &d.Revision, &raw, &d.Patch.ChangeCover, &d.Patch.Cover, &gallery, &d.Profile, &version, &base)
	if e == nil {
		s.write.Lock()
		stale := s.edits != nil && s.edits[id] != version
		s.write.Unlock()
		if stale {
			return d, ErrEditChanged
		}
	}
	if e == nil && gallery != nil {
		if e = json.Unmarshal(gallery, &d.Patch.Pictures); e == nil {
			if d.Patch.Pictures == nil {
				return d, errors.New("草稿图片列表无效")
			}
			d.Patch = d.Patch.Pictures.Patch()
			d.Patch.PictureBase = base
			e = d.Patch.Validate()
		}
	}
	if e == nil {
		e = json.Unmarshal(raw, &d.Patch.Tags)
	}
	if e != nil {
		return d, fmt.Errorf("无法恢复第 %d 首草稿 · %w", id, e)
	}
	return d, nil
}

// RecoveryHint reads two scalar values on the existing startup connection.
// Even a large rename plan stays on disk until the user opens the report.
func (s *Store) RecoveryHint() (sheet bool, remaining int, err error) {
	err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM lyric_recovery),
 coalesce((SELECT total-done FROM last_job j WHERE j.single=1 AND j.done<j.total
 AND EXISTS(SELECT 1 FROM job_options o WHERE o.single=1 AND o.started=j.started)),0)`).Scan(&sheet, &remaining)
	return
}

func (s *Store) Recovery(ctx context.Context) (Recovery, error) {
	var r Recovery
	var version int64
	err := s.db.QueryRowContext(ctx, "SELECT track_id,path,revision,data,coalesce((SELECT version FROM edit_versions WHERE id=0),1) FROM lyric_recovery WHERE single=1").Scan(&r.TrackID, &r.Path, &r.Revision, &r.Data, &version)
	if err == nil {
		s.write.Lock()
		stale := s.edits != nil && s.edits[0] != version
		s.write.Unlock()
		if stale {
			return Recovery{}, ErrEditChanged
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return r, errors.New("没有需要恢复的歌词工作台")
	}
	return r, err
}

// An empty patch drops the corresponding entry. A nil sheet means no
// change, and an empty sheet clears the previous workbench snapshot.
func (s *Store) StoreEdits(changes map[int64]TableChange, sheet *Recovery) error {
	if len(changes) == 0 && sheet == nil {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	ids := make([]int64, 0, len(changes)+1)
	for id := range changes {
		ids = append(ids, id)
	}
	if sheet != nil {
		ids = append(ids, 0)
	}
	if e = s.checkEdits(tx, ids); e != nil {
		return e
	}
	if len(changes) > 0 {
		put, e := tx.Prepare(`INSERT OR REPLACE INTO drafts(track_id,size,modified,revision,fields,has_art,art)
   SELECT id,?,?,?,?,?,? FROM tracks WHERE id=? AND (?='' OR path=?) AND (? IS NULL OR file_key IS NULL OR file_key=?)`)
		if e != nil {
			return e
		}
		defer put.Close()
		for id, d := range changes {
			if d.Patch.Empty() {
				if _, e = tx.Exec("DELETE FROM drafts WHERE track_id=?", id); e != nil {
					return e
				}
				continue
			}
			raw, e := json.Marshal(d.Patch.Tags)
			if e != nil {
				return e
			}
			cover := d.Patch.Cover
			if d.Patch.Pictures != nil {
				cover = nil
			}
			key := fileKeyArg(d.FileKey)
			result, e := put.Exec(d.Stamp.Size, d.Stamp.Modified, d.Revision, raw, d.Patch.ChangeCover, cover, id, d.Path, d.Path, key, key)
			if e != nil {
				return e
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return ErrEditChanged
			}
			if d.Patch.Pictures != nil {
				// A non-nil empty list means remove all pictures, not just the front cover.
				data, err := json.Marshal(d.Patch.Pictures)
				if err != nil {
					return err
				}
				if _, err = tx.Exec("INSERT INTO draft_galleries(track_id,pictures) VALUES(?,?)", id, data); err != nil {
					return err
				}
				if d.Patch.PictureBase != "" {
					if _, err = tx.Exec("INSERT INTO draft_picture_bases VALUES(?,?)", id, d.Patch.PictureBase); err != nil {
						return err
					}
				}
			}
			if d.Profile != "" {
				if _, e = tx.Exec("INSERT OR REPLACE INTO draft_profiles SELECT track_id,? FROM drafts WHERE track_id=?", d.Profile, id); e != nil {
					return e
				}
			}
		}
	}
	if sheet != nil {
		if len(sheet.Data) == 0 {
			_, e = tx.Exec("DELETE FROM lyric_recovery")
		} else {
			_, e = tx.Exec("INSERT OR REPLACE INTO lyric_recovery VALUES(1,?,?,?,?)", sheet.TrackID, sheet.Path, sheet.Revision, sheet.Data)
		}
		if e != nil {
			return e
		}
	}
	return s.commitEdits(tx, ids)
}
