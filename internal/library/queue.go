package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"strings"
	"time"

	"meikotag/internal/media"
)

// job_items is both the queue and the latest report. A state of zero is
// pending. The FK nulls a deleted track so SQLite rowid reuse cannot redirect
// a resumed write to another song.
const queueSchema = `
CREATE TABLE IF NOT EXISTS job_options(single INTEGER PRIMARY KEY,started INTEGER NOT NULL,options TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS completions(
 track_id INTEGER NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
 profile TEXT NOT NULL, size INTEGER NOT NULL, modified INTEGER NOT NULL,
 revision TEXT NOT NULL, token BLOB NOT NULL, PRIMARY KEY(track_id,profile)) WITHOUT ROWID;
`

type WorkItem struct {
	Seq, ID         int64
	HasDraft        bool
	Revision, Token string
	Size, Modified  int64
}
type QueueResult struct {
	Seq int64
	Outcome
}
type Completion struct{ Profile, Revision, Token string }

// PrepareBatch publishes a new selection and its options atomically.
// It consumes immutable selection snapshots a page at a time.
func (s *Store) PrepareBatch(ctx context.Context, n int, ids iter.Seq[int64], options string) (BatchStats, error) {
	b := BatchStats{Started: time.Now().UnixNano(), Total: n, Options: options}
	if n <= 0 || options == "" {
		return b, errors.New("请选择要处理的曲目")
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return b, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "DELETE FROM job_items"); e != nil {
		return b, e
	}
	const prefix = "INSERT INTO job_items(track_id,state,note) "
	block := make([]int64, 0, 1024)
	inserted := 0
	flush := func() error {
		if len(block) == 0 {
			return nil
		}
		first, last := block[0], block[len(block)-1]
		contiguous := last-first == int64(len(block)-1) || first-last == int64(len(block)-1)
		step := int64(1)
		if last < first {
			step = -1
		}
		if contiguous {
			for i, id := range block {
				if id != first+int64(i)*step {
					contiguous = false
					break
				}
			}
		}
		var res sql.Result
		var err error
		if contiguous {
			q := prefix + "SELECT id,0,'' FROM tracks WHERE id BETWEEN ? AND ? ORDER BY id"
			if step < 0 {
				q += " DESC"
			}
			res, err = tx.ExecContext(ctx, q, min(first, last), max(first, last))
		} else {
			// json_each preserves the order of a filtered or manually sorted list.
			res, err = tx.ExecContext(ctx, prefix+"SELECT value,0,'' FROM json_each(?)", idList(block, '[', ']'))
		}
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		inserted += int(count)
		block = block[:0]
		return nil
	}
	for id := range ids {
		block = append(block, id)
		if len(block) == cap(block) {
			if e = flush(); e != nil {
				return b, e
			}
		}
	}
	if e = flush(); e != nil {
		return b, e
	}
	if inserted != n {
		return b, errors.New("曲库选择已变动，请重新选择")
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO job_options VALUES(1,?,?)", b.Started, options); e != nil {
		return b, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO last_job VALUES(1,?,?,0,0,0,0)", b.Started, n); e != nil {
		return b, e
	}
	return b, tx.Commit()
}

// WorkPage uses a seek cursor. Results may arrive in any order, so a page
// number or a single "last completed ID" is not a safe resume marker.
func (s *Store) WorkPage(ctx context.Context, started, after int64, state int, profile string) ([]WorkItem, error) {
	const q = `SELECT j.seq,coalesce(j.track_id,0),coalesce(c.revision,''),coalesce(c.token,''),coalesce(c.size,0),coalesce(c.modified,0), EXISTS(SELECT 1 FROM drafts d WHERE d.track_id=j.track_id)
 FROM job_items j LEFT JOIN completions c ON c.track_id=j.track_id AND c.profile=?
 WHERE j.state=? AND j.seq>? AND (SELECT started FROM last_job WHERE single=1)=? ORDER BY j.seq LIMIT 128`
	rows, err := s.db.QueryContext(ctx, q, profile, state, after, started)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkItem
	for rows.Next() {
		var w WorkItem
		if err = rows.Scan(&w.Seq, &w.ID, &w.Revision, &w.Token, &w.Size, &w.Modified, &w.HasDraft); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Checkpoint updates both the counters and the individual results in one
// transaction. Use the application context while draining a canceled job.
func (s *Store) Checkpoint(ctx context.Context, b BatchStats, from int, items []QueueResult) error {
	if len(items) == 0 {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE last_job SET done=?,written=?,skipped=?,failed=? WHERE single=1 AND started=?", b.Done, b.Written, b.Skipped, b.Failed, b.Started)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("批量处理记录已变更")
	}
	stmt, err := tx.PrepareContext(ctx, "UPDATE job_items SET state=?,note=? WHERE seq=? AND state=?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, v := range items {
		note := v.Note
		if len(note) > 2048 {
			note = strings.ToValidUTF8(note[:2048], "") + "…"
		}
		res, err := stmt.ExecContext(ctx, v.State, note, v.Seq, from)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("第 %d 项任务状态已变更", v.Seq)
		}
	}
	return tx.Commit()
}

func recordCompletion(tx *sql.Tx, t media.Summary, c Completion) error {
	_, err := tx.Exec("INSERT OR REPLACE INTO completions VALUES(?,?,?,?,?,?)", t.ID, c.Profile, t.Size, t.Modified, c.Revision, []byte(c.Token))
	return err
}
func (s *Store) RecordFill(r media.Record, receipt media.Receipt, profile string) error {
	if profile == "" {
		return s.RecordSave(r.Summary, receipt)
	}
	return s.put([]media.Summary{r.Summary}, &receipt, nil, "", Completion{profile, r.Revision, r.CacheToken()})
}
func (s *Store) MarkFilled(ctx context.Context, r media.Record, profile string) error {
	if profile == "" {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = recordCompletion(tx, r.Summary, Completion{profile, r.Revision, r.CacheToken()}); err != nil {
		return err
	}
	return tx.Commit()
}

// CompletedItems uses the same completion stamps as the write queue without
// replacing it. Previewing a new selection must never discard a paused job.
func (s *Store) CompletedItems(ctx context.Context, ids []int64, profile string) (map[int64]WorkItem, error) {
	if len(ids) == 0 || profile == "" {
		return nil, nil
	}
	if len(ids) > 1024 {
		return nil, errors.New("一次最多查询 1024 条补全记录")
	}
	rows, err := s.db.QueryContext(ctx, "SELECT track_id,revision,token,size,modified FROM completions WHERE profile=? AND track_id IN "+idSet(ids), profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out map[int64]WorkItem
	for rows.Next() {
		var w WorkItem
		if err := rows.Scan(&w.ID, &w.Revision, &w.Token, &w.Size, &w.Modified); err != nil {
			return nil, err
		}
		if out == nil {
			out = make(map[int64]WorkItem)
		}
		out[w.ID] = w
	}
	return out, rows.Err()
}
