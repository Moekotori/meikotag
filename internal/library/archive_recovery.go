package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"meikotag/internal/media"
)

const archiveSchema = `CREATE TABLE IF NOT EXISTS archive_pending(
 single INTEGER PRIMARY KEY CHECK(single=1),job TEXT NOT NULL,payload BLOB NOT NULL);`
const archiveLimit = 96 << 20

// The lock spans the slow copy without holding an index transaction. A
// second editor opening the same index cannot recover a live operation.
// Only the journal and its final commit use the stricter durability mode.
func (s *Store) archiveLease(ctx context.Context, run func(*sql.Conn) error) error {
	file, e := os.OpenFile(s.archiveLock, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer file.Close()
	if e = lockArchiveFile(file); e != nil {
		return errors.New("另一窗口正在归档，请稍后重试")
	}
	conn, e := s.db.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	if _, e = conn.ExecContext(ctx, "PRAGMA synchronous=FULL"); e != nil {
		return e
	}
	defer conn.ExecContext(context.Background(), "PRAGMA synchronous=NORMAL")
	return run(conn)
}
func (j *archiveJob) persist(ctx context.Context, c *sql.Conn) error {
	raw, e := json.Marshal(j)
	if e != nil {
		return e
	}
	if len(raw) > archiveLimit {
		return errors.New("归档记录过大，请分批操作")
	}
	if !j.Ready {
		_, e = c.ExecContext(ctx, "INSERT INTO archive_pending VALUES(1,?,?)", j.ID, raw)
		return e
	}
	r, e := c.ExecContext(ctx, "UPDATE archive_pending SET payload=? WHERE single=1 AND job=?", raw, j.ID)
	return changedArchive(r, e)
}
func changedArchive(r sql.Result, e error) error {
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e != nil || n != 1 {
		return errors.New("归档恢复记录已变化")
	}
	return nil
}
func (j *archiveJob) validate() error {
	id, e := hex.DecodeString(j.ID)
	if e != nil || len(id) != 16 || len(j.Steps) == 0 || len(j.Steps) > 200000 {
		return errors.New("归档恢复记录无效")
	}
	for _, step := range j.Steps {
		for _, path := range []string{step.From, step.To} {
			if !filepath.IsAbs(path) || filepath.Clean(path) != path || !filepath.IsLocal(filepath.Base(path)) || strings.ContainsAny(path, "\r\n\x00") {
				return errors.New("归档恢复路径无效")
			}
		}
		if len(step.Key) == 0 || j.Ready && len(step.Digest) != sha256.Size {
			return errors.New("归档身份记录不完整")
		}
		if step.Temp {
			name := filepath.Base(step.From)
			if filepath.Dir(step.From) != filepath.Dir(step.To) || !strings.HasPrefix(name, j.prefix()) || !strings.HasSuffix(name, ".tmp") {
				return errors.New("归档临时路径无效")
			}
		} else {
			dir := filepath.Dir(step.To)
			name := filepath.Base(step.To)
			if !j.Ready || filepath.Base(dir) != media.BackupFolder || dir != filepath.Dir(step.From) && filepath.Dir(dir) != filepath.Dir(step.From) || !strings.HasPrefix(name, "archive-"+j.ID+"-") || !strings.HasSuffix(name, ".bak") {
				return errors.New("原件备份记录无效")
			}
		}
	}
	return nil
}
func (s archiveStep) owns(path string, stamp bool) (bool, error) {
	st, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !st.Mode().IsRegular() {
		return false, nil
	}
	if stamp && (st.Size() != s.Stamp.Size || st.ModTime().UnixNano() != s.Stamp.Modified) {
		return false, nil
	}
	key, _, e := media.MoveKeys(path, st)
	if e != nil || key == "" {
		return false, e
	}
	if key == string(s.Key) {
		return true, nil
	}
	// NTFS may tunnel the old playlist's creation time into a newly
	// published file. Require the same volume + file reference, stamp
	// and full digest before accepting this specific key difference.
	if stamp && runtime.GOOS == "windows" && len(key) == 20 && len(s.Key) == 20 && key[:12] == string(s.Key[:12]) && len(s.Digest) == sha256.Size {
		return true, verifyList(path, st, [sha256.Size]byte(s.Digest))
	}
	return false, nil
}
func (j *archiveJob) discardTemps() error {
	var issue error
	for _, v := range j.Steps {
		if !v.Temp {
			continue
		}
		owned, e := v.owns(v.From, j.Ready)
		if e == nil && owned {
			// A copied read-only file is private to this job.
			if st, err := os.Lstat(v.From); err == nil && st.Mode().Perm()&0200 == 0 {
				e = os.Chmod(v.From, 0600)
			}
			if e == nil {
				e = os.Remove(v.From)
			}
		}
		if e != nil {
			issue = errors.Join(issue, e)
		}
	}
	return issue
}
func (j *archiveJob) restore(ctx context.Context, s archiveStep) error {
	original, e := s.owns(s.From, true)
	if e != nil || original {
		return e
	}
	published, e := s.owns(s.To, true)
	if e != nil {
		return e
	}
	if !published {
		// A staged output may already have been removed by a prior recovery.
		// Never touch an unrelated file at either pathname.
		if s.Temp {
			return nil
		}
		return fmt.Errorf("无法确认原件或备份 · %s · %s", s.From, s.To)
	}
	if e = checkDestination(s.From); e != nil {
		return fmt.Errorf("恢复位置已被占用，文件保留在 %s · %w", s.To, e)
	}
	for _, path := range []string{s.From, s.To} {
		if _, e = archiveDir(filepath.Dir(path)); e != nil {
			return e
		}
	}
	f, e := os.Open(s.To)
	if e != nil {
		return e
	}
	hash := sha256.New()
	n, e := archiveCopy(ctx, hash, io.LimitReader(f, s.Stamp.Size+1), j.buf)
	f.Close()
	if e != nil {
		return e
	}
	if n != s.Stamp.Size || !bytes.Equal(hash.Sum(nil), s.Digest) {
		return fmt.Errorf("文件内容有变，已保留 · %s", s.To)
	}
	if owned, e := s.owns(s.To, true); e != nil || !owned {
		return media.ErrChanged
	}
	if e = archiveRename(s.To, s.From); e != nil {
		return fmt.Errorf("无法恢复 %s · 原件位于 %s · %w", s.From, s.To, e)
	}
	if owned, e := s.owns(s.From, true); e != nil || !owned {
		return media.ErrChanged
	}
	return nil
}

// The journal is removed in the same transaction as the index change.
// Its presence therefore always means "restore the old layout". A failed
// recovery leaves the journal for retry and never replaces an occupied path.
func recoverArchive(ctx context.Context, c *sql.Conn) (bool, error) {
	var raw []byte
	var id string
	e := c.QueryRowContext(ctx, "SELECT job,CASE WHEN length(payload)<=? THEN payload END FROM archive_pending WHERE single=1", archiveLimit).Scan(&id, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	var j archiveJob
	if e = json.Unmarshal(raw, &j); e != nil || j.ID != id {
		return false, errors.New("无法读取归档恢复记录，已保留文件")
	}
	if e = j.validate(); e != nil {
		return false, e
	}
	if j.Ready {
		j.buf = make([]byte, 256<<10)
		for i := len(j.Steps) - 1; i >= 0; i-- {
			if e = ctx.Err(); e != nil {
				return false, e
			}
			if e = j.restore(ctx, j.Steps[i]); e != nil {
				return false, e
			}
		}
	}
	if e = j.discardTemps(); e != nil {
		return false, e
	}
	e = changedArchive(c.ExecContext(ctx, "DELETE FROM archive_pending WHERE single=1 AND job=?", j.ID))
	return e == nil, e
}

func (s *Store) RecoverArchive(ctx context.Context) (bool, error) {
	var pending bool
	if e := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM archive_pending)").Scan(&pending); e != nil || !pending {
		return false, e
	}
	var done bool
	e := s.archiveLease(ctx, func(c *sql.Conn) error {
		s.write.Lock()
		defer s.write.Unlock()
		var err error
		done, err = recoverArchive(ctx, c)
		return err
	})
	return done, e
}
