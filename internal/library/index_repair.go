package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"meikotag/internal/media"
)

// Repair receipts are independent of the replaceable "last job". The audio
// is already committed. Repair is only allowed to read it and update SQLite.
const repairSchema = `CREATE TABLE IF NOT EXISTS index_repairs(
 track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE,
 ticket BLOB NOT NULL);`
const IndexRepairPrefix = "已写入，索引待修复 · "
const IndexRescanPrefix = "已写入，请重新扫描 · "

var ErrRepairUnrecorded = errors.New("无法记录索引修复信息")

type indexTicket struct {
	Receipt            media.Receipt
	FileKey            []byte
	Companion, Profile string
	Edit               int64
}

func (s *Store) RecordFill(r media.Record, receipt media.Receipt, profile string, edit int64) error {
	return s.recordFill(r, &indexSave{Receipt: receipt, edit: edit}, profile)
}

func (s *Store) RecordBatchFill(r media.Record, receipt media.Receipt, profile string, item WorkItem, partial bool) error {
	saved := &indexSave{Receipt: receipt, edit: item.Edit}
	if partial && item.Started != 0 {
		saved.partial = &item
	}
	return s.recordFill(r, saved, profile)
}

func (s *Store) recordFill(r media.Record, saved *indexSave, profile string) error {
	err := s.indexRecord(r, saved, profile)
	if err == nil {
		return nil
	}
	ticket, e := json.Marshal(indexTicket{saved.Receipt, []byte(r.FileKey), r.CompanionKey, profile, saved.edit})
	if e == nil {
		s.write.Lock()
		var result sql.Result
		result, e = s.db.Exec("INSERT OR REPLACE INTO index_repairs SELECT id,? FROM tracks WHERE id=? AND path=?", ticket, r.ID, r.Path)
		if e == nil {
			if n, _ := result.RowsAffected(); n != 1 {
				e = media.ErrChanged
			}
		}
		s.write.Unlock()
	}
	if e != nil {
		return fmt.Errorf("%w · %w · %v", ErrRepairUnrecorded, err, e)
	}
	return err
}

func (s *Store) indexRecord(r media.Record, saved *indexSave, profile string) error {
	if profile == "" {
		return s.put([]media.Summary{r.Summary}, saved, nil, "")
	}
	return s.put([]media.Summary{r.Summary}, saved, nil, "", Completion{profile, r.Revision, r.CacheToken()})
}

func (s *Store) PendingRepairs() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM index_repairs").Scan(&n)
	return n, err
}

// Do not hold an SQLite transaction or cursor while inspecting a file.
// An invalidated receipt stays visible, and never causes an audio rewrite.
func (s *Store) RepairIndexes(ctx context.Context, done func(int64)) (int, error) {
	var cursor int64
	var first error
	repaired := 0
	for {
		var raw []byte
		var path string
		err := s.db.QueryRowContext(ctx, `SELECT i.track_id,t.path,i.ticket FROM index_repairs i JOIN tracks t ON t.id=i.track_id
   WHERE i.track_id>? ORDER BY i.track_id LIMIT 1`, cursor).Scan(&cursor, &path, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return repaired, first
		}
		if err != nil {
			return repaired, err
		}
		if err = s.repairIndex(ctx, cursor, path, raw); err != nil {
			if first == nil {
				first = fmt.Errorf("索引未修复 · %s · %w", path, err)
			}
			continue
		}
		repaired++
		if done != nil {
			done(cursor)
		}
	}
}
func (s *Store) repairIndex(ctx context.Context, id int64, path string, raw []byte) error {
	var t indexTicket
	if err := json.Unmarshal(raw, &t); err != nil {
		return err
	}
	if t.Receipt.Path != path || t.Receipt.AfterRevision == "" {
		return media.ErrChanged
	}
	r, err := media.Read(path)
	if err != nil {
		return err
	}
	if r.Stamp != t.Receipt.After || r.Revision != t.Receipt.AfterRevision || r.FileKey != string(t.FileKey) || r.CompanionKey != t.Companion {
		return media.ErrChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	r.ID = id
	return s.indexRecord(r, &indexSave{Receipt: t.Receipt, edit: t.Edit, ticket: raw}, t.Profile)
}

func finishRepair(tx *sql.Tx, id int64, raw []byte) error {
	res, err := tx.Exec("DELETE FROM index_repairs WHERE track_id=? AND ticket=?", id, raw)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return media.ErrChanged
	}
	_, err = tx.Exec("UPDATE job_items SET note='已写入，索引已修复' WHERE track_id=? AND state=? AND note GLOB ?", id, Written, IndexRepairPrefix+"*")
	return err
}
