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
CREATE TABLE IF NOT EXISTS track_companions(track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE, identity TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS job_inputs(
 seq INTEGER PRIMARY KEY REFERENCES job_items(seq) ON DELETE CASCADE,
 path TEXT NOT NULL,size INTEGER NOT NULL,modified INTEGER NOT NULL,file_key BLOB,
 companion TEXT,edit INTEGER NOT NULL);

CREATE TABLE IF NOT EXISTS job_options(single INTEGER PRIMARY KEY,started INTEGER NOT NULL,options TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS completions(
 track_id INTEGER NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
 profile TEXT NOT NULL, size INTEGER NOT NULL, modified INTEGER NOT NULL,
 revision TEXT NOT NULL, token BLOB NOT NULL, PRIMARY KEY(track_id,profile)) WITHOUT ROWID;
`

type WorkItem struct {
	Seq, ID, Started       int64
	HasDraft, InputChanged bool
	FileKey, CompanionKey  string
	Edit                   int64
	Revision, Token        string
	Size, Modified         int64
}

// Fetch the row and its input version in one snapshot. A second Page query
// could pick up a different track after an intervening removal or rescan.
type QueuedTrack struct {
	WorkItem
	Track media.Summary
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
	// Capture the selected files in the same transaction as their queue.
	// Completion stamps describe past work and cannot identify a pending item.
	if _, e = tx.ExecContext(ctx, `INSERT INTO job_inputs(seq,path,size,modified,file_key,companion,edit)
 SELECT j.seq,t.path,t.size,t.modified,t.file_key,k.identity,CASE WHEN d.track_id IS NULL THEN 0 ELSE coalesce(v.version,1) END
 FROM job_items j JOIN tracks t ON t.id=j.track_id
 LEFT JOIN track_companions k ON k.track_id=t.id
 LEFT JOIN drafts d ON d.track_id=t.id LEFT JOIN edit_versions v ON v.id=t.id`); e != nil {
		return b, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO job_options VALUES(1,?,?)", b.Started, options); e != nil {
		return b, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO last_job VALUES(1,?,?,0,0,0,0)", b.Started, n); e != nil {
		return b, e
	}
	return b, tx.Commit()
}

const changedInput = `i.seq IS NULL OR EXISTS(SELECT 1 FROM index_repairs x WHERE x.track_id=j.track_id) OR
 (i.path,i.size,i.modified,i.file_key,i.companion,i.edit) IS NOT
 (t.path,t.size,t.modified,t.file_key,k.identity,CASE WHEN d.track_id IS NULL THEN 0 ELSE coalesce(v.version,1) END)`
const inputTables = ` FROM job_items j LEFT JOIN job_inputs i ON i.seq=j.seq LEFT JOIN tracks t ON t.id=j.track_id
 LEFT JOIN track_companions k ON k.track_id=j.track_id
 LEFT JOIN drafts d ON d.track_id=j.track_id LEFT JOIN edit_versions v ON v.id=j.track_id `

// WorkPage uses a seek cursor. Results may arrive in any order, so a page
// number or a single "last completed ID" is not a safe resume marker.
func (s *Store) WorkPage(ctx context.Context, started, after int64, state int, profile string) ([]QueuedTrack, error) {
	const q = `SELECT j.seq,coalesce(c.revision,''),coalesce(c.token,''),coalesce(c.size,0),coalesce(c.modified,0),d.track_id IS NOT NULL,
 coalesce(i.file_key,''),coalesce(i.companion,''),coalesce(i.edit,0),` + changedInput + `,
 coalesce(t.id,0),coalesce(t.path,''),coalesce(t.size,0),coalesce(t.modified,0),
 coalesce(t.title,''),coalesce(t.artist,''),coalesce(t.album,''),coalesce(t.format,''),
 coalesce(t.ms,0),coalesce(t.lyrics,0),coalesce(t.cover,0),coalesce(t.rate,0),coalesce(t.bits,0),coalesce(t.kbps,0),coalesce(t.echo_title,'')` + inputTables + `
 LEFT JOIN completions c ON c.track_id=j.track_id AND c.profile=?
 WHERE j.state=? AND j.seq>? AND (SELECT started FROM last_job WHERE single=1)=? ORDER BY j.seq LIMIT 128`
	rows, err := s.db.QueryContext(ctx, q, profile, state, after, started)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QueuedTrack
	for rows.Next() {
		var w QueuedTrack
		fields := []any{&w.Seq, &w.Revision, &w.Token, &w.Size, &w.Modified, &w.HasDraft, &w.FileKey, &w.CompanionKey, &w.Edit, &w.InputChanged}
		if err = rows.Scan(append(fields, summaryFields(&w.Track)...)...); err != nil {
			return nil, err
		}
		w.Started, w.ID = started, w.Track.ID
		w.Track.FileKey, w.Track.CompanionKey = w.FileKey, w.CompanionKey
		out = append(out, w)
	}
	return out, rows.Err()
}

// A network request or an ECHO lookup can outlive the user's selection.
// Never keep the SQLite reader open while waiting for either of them.
func (s *Store) CheckWork(ctx context.Context, w WorkItem) error {
	var changed bool
	const q = "SELECT " + changedInput + inputTables + " WHERE j.seq=? AND j.track_id=? AND (SELECT started FROM last_job WHERE single=1)=?"
	err := s.db.QueryRowContext(ctx, q, w.Seq, w.ID, w.Started).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) || changed {
		return errors.New("任务、文件或草稿已变化，请重新核对")
	}
	return err
}

// RepairBatchFileKey handles older Windows saves that indexed the temporary
// creation time but recorded the final change token. Do not trust a file ID
// or matching tags alone. The same transaction must prove the completion,
// recheck this queued selection and correct both copies of the identity.
func (s *Store) RepairBatchFileKey(ctx context.Context, w WorkItem, r media.Record) (bool, error) {
	if w.Started == 0 || w.ID != r.ID || w.HasDraft || w.InputChanged || w.CompanionKey != r.CompanionKey ||
		r.Revision == "" || !r.DiffersOnlyByCreationTime(w.FileKey) {
		return false, nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	const repair = `UPDATE job_inputs SET file_key=? WHERE seq=(
 SELECT j.seq` + inputTables + `
 JOIN completions c ON c.track_id=t.id AND c.size=t.size AND c.modified=t.modified
 WHERE j.seq=? AND j.track_id=? AND j.state=0 AND (SELECT started FROM last_job WHERE single=1)=?
 AND t.path=? AND t.size=? AND t.modified=? AND t.file_key=? AND d.track_id IS NULL
 AND c.revision=? AND c.token=? AND NOT (` + changedInput + `) LIMIT 1)`
	key, old := []byte(r.FileKey), []byte(w.FileKey)
	res, err := tx.ExecContext(ctx, repair, key, w.Seq, w.ID, w.Started, r.Path, r.Size, r.Modified, old, r.Revision, []byte(r.CacheToken()))
	if err != nil {
		return false, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return false, e
	}
	res, err = tx.ExecContext(ctx, "UPDATE tracks SET file_key=? WHERE id=? AND file_key=?", key, w.ID, old)
	if err != nil {
		return false, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return false, e
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Advance only this run's partially written item. Retrying a missing field
// must accept our own verified output, never an unrelated later reindex.
func advancePartial(tx *sql.Tx, w WorkItem, t media.Summary) error {
	_, err := tx.Exec(`UPDATE job_inputs SET size=?,modified=?,file_key=?,companion=nullif(?,''),edit=0
 WHERE seq=? AND path=? AND EXISTS(SELECT 1 FROM job_items j WHERE j.seq=job_inputs.seq AND j.track_id=?)
 AND (SELECT started FROM last_job WHERE single=1)=?`, t.Size, t.Modified, fileKeyArg(t.FileKey), t.CompanionKey, w.Seq, t.Path, t.ID, w.Started)
	return err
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
