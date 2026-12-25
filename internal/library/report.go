package library

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
)

// Persist one run in the local index. A large job keeps only a block of
// results in memory, and the UI can revisit a failure after restarting.
const reportSchema = `
CREATE TABLE IF NOT EXISTS last_job(
 single INTEGER PRIMARY KEY, started INTEGER NOT NULL, total INTEGER NOT NULL,
 done INTEGER NOT NULL, written INTEGER NOT NULL, skipped INTEGER NOT NULL, failed INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS job_items(
 seq INTEGER PRIMARY KEY, track_id INTEGER REFERENCES tracks(id) ON DELETE SET NULL,
 state INTEGER NOT NULL, note TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS job_by_state ON job_items(state,seq);
CREATE INDEX IF NOT EXISTS job_by_track ON job_items(track_id);
`

type BatchStats struct {
	Options                               string
	Started                               int64
	Total, Done, Written, Skipped, Failed int
	// ToReview is a subset of Skipped, derived from the persisted notes.
	ToReview int
	ToRepair int // subset of written items awaiting an index-only retry
}

const (
	AnyState = iota
	Written
	Skipped
	Failed
	Pending           // only used by the viewer. Stored state zero means pending.
	MatchReview       // viewer filter, never a stored state
	MatchReviewPrefix = "待手选 · "
	ReportPageSize    = 32
)

type Outcome struct {
	ID    int64
	State int
	Note  string
}
type OutcomeRow struct {
	Outcome
	Title, Path string
}

func (s *Store) SaveOutcomes(ctx context.Context, stats BatchStats, items []Outcome) error {
	if len(items) == 0 {
		return nil
	}
	s.write.Lock()
	defer s.write.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if stats.Done == len(items) {
		if _, e = tx.ExecContext(ctx, "DELETE FROM job_items"); e != nil {
			return e
		}
	} else {
		var previous int
		if e = tx.QueryRowContext(ctx, "SELECT done FROM last_job WHERE single=1 AND started=?", stats.Started).Scan(&previous); e != nil || previous != stats.Done-len(items) {
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return e
			}
			return errors.New("另一项批量任务已更新报告")
		}
	}
	stmt, e := tx.PrepareContext(ctx, `INSERT INTO job_items(track_id,state,note) VALUES((SELECT id FROM tracks WHERE id=?),?,?)`)
	if e != nil {
		return e
	}
	defer stmt.Close()
	for _, row := range items {
		note := row.Note
		if len(note) > 2048 {
			note = strings.ToValidUTF8(note[:2048], "") + "…"
		}
		if _, e = stmt.ExecContext(ctx, row.ID, row.State, note); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR REPLACE INTO last_job VALUES(1,?,?,?,?,?,?)", stats.Started, stats.Total, stats.Done, stats.Written, stats.Skipped, stats.Failed); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) LastBatch(ctx context.Context) (b BatchStats, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT j.started,total,done,written,skipped,failed,coalesce(o.options,''),
		CASE WHEN skipped>0 THEN (SELECT COUNT(*) FROM job_items WHERE state=? AND note GLOB ?) ELSE 0 END,
  (SELECT count(*) FROM index_repairs i WHERE EXISTS(SELECT 1 FROM job_items w WHERE w.track_id=i.track_id AND w.state=? AND w.note GLOB ?))
  FROM last_job j LEFT JOIN job_options o ON o.started=j.started WHERE j.single=1`,
		Skipped, MatchReviewPrefix+"*", Written, IndexRepairPrefix+"*").Scan(&b.Started, &b.Total, &b.Done, &b.Written, &b.Skipped, &b.Failed, &b.Options, &b.ToReview, &b.ToRepair)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// A bulk selection must describe exactly the same group as the paged view.
func reportFilter(state int) (string, []any) {
	switch state {
	case AnyState:
		return " WHERE state<>0", nil
	case Pending:
		return " WHERE state=0", nil
	case Written, Skipped, Failed:
		return " WHERE state=?", []any{state}
	case MatchReview:
		return " WHERE state=? AND note GLOB ?", []any{Skipped, MatchReviewPrefix + "*"}
	}
	return "", nil
}

func (s *Store) ReportPage(ctx context.Context, started int64, state, page int) ([]OutcomeRow, error) {
	where, args := reportFilter(state)
	if page < 0 || where == "" {
		return nil, errors.New("无效的报告页")
	}
	// Limit the indexed result first, then fetch names for only this page.
	q := `SELECT coalesce(t.id,0),j.state,j.note,coalesce(t.path,''),coalesce(nullif(t.title,''),t.echo_title,'')
      FROM (SELECT seq,track_id,state,note FROM job_items` + where + ` ORDER BY seq LIMIT ? OFFSET ?) AS j
      LEFT JOIN tracks t ON t.id=j.track_id WHERE (SELECT started FROM last_job WHERE single=1)=? ORDER BY j.seq`
	rows, e := s.db.QueryContext(ctx, q, append(args, ReportPageSize, page*ReportPageSize, started)...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]OutcomeRow, 0, ReportPageSize)
	for rows.Next() {
		var row OutcomeRow
		if e = rows.Scan(&row.ID, &row.State, &row.Note, &row.Path, &row.Title); e != nil {
			return nil, e
		}
		if state == Pending {
			row.State = Pending
			row.Note = row.Path
		}
		if row.ID == 0 {
			row.Title = "已移出曲库"
		} else if row.Title == "" {
			row.Title = strings.TrimSuffix(filepath.Base(row.Path), filepath.Ext(row.Path))
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
