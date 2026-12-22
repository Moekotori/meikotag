package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"meikotag/internal/media"
)

type RenamePlan struct {
	ID       int64
	From, To string
	Stamp    media.Stamp
	original os.FileInfo
	backup   os.FileInfo
}

func checkDestination(path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return fmt.Errorf("目标已存在 · %s", filepath.Base(path))
		}
		return err
	}
	return nil
}

func regular(path string, stamp media.Stamp) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() != stamp.Size || fi.ModTime().UnixNano() != stamp.Modified {
		return nil, media.ErrChanged
	}
	return fi, nil
}
func backupOf(path string) string {
	return filepath.Join(filepath.Dir(path), media.BackupFolder, filepath.Base(path)+".bak")
}

func (s *Store) PlanRename(ctx context.Context, t media.Summary, to string) (RenamePlan, error) {
	p := RenamePlan{ID: t.ID, From: t.Path, To: to, Stamp: t.Stamp}
	if strings.EqualFold(t.Path, to) {
		return p, errors.New("文件名没有变化或仅大小写不同")
	}
	if filepath.Dir(to) != filepath.Dir(t.Path) || filepath.Ext(to) != filepath.Ext(t.Path) || !filepath.IsLocal(filepath.Base(to)) || strings.ContainsAny(filepath.Base(to), ":*?") {
		return p, errors.New("只允许在原目录保留扩展名重命名")
	}
	refs, err := s.EchoRefs(ctx, t.ID)
	if err != nil {
		return p, err
	}
	if len(refs) > 0 {
		return p, errors.New("已关联 ECHO，请在源库中管理路径")
	}
	if err = checkDestination(to); err != nil {
		return p, err
	}
	var occupied bool
	if err = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tracks WHERE path=?) OR EXISTS(SELECT 1 FROM history WHERE path=? COLLATE NOCASE)", to, to).Scan(&occupied); err != nil {
		return p, err
	}
	if occupied {
		return p, errors.New("目标路径已有索引或恢复记录")
	}
	p.original, err = regular(t.Path, t.Stamp)
	if err != nil {
		return p, err
	}
	if err = checkDestination(backupOf(to)); err != nil {
		return p, err
	}
	rec, lookup := s.readReceipt(ctx, t.Path)
	switch {
	case errors.Is(lookup, sql.ErrNoRows):
		if _, e := os.Lstat(backupOf(t.Path)); !errors.Is(e, os.ErrNotExist) {
			if e != nil {
				return p, e
			}
			return p, errors.New("找到未登记的备份，无法确认归属，已保留原名")
		}
	case lookup != nil:
		return p, lookup
	default:
		if rec.Backup != backupOf(t.Path) || rec.After != t.Stamp {
			return p, errors.New("恢复记录已过期")
		}
		dir, e := os.Lstat(filepath.Dir(rec.Backup))
		if e != nil || !dir.IsDir() || dir.Mode()&os.ModeSymlink != 0 {
			return p, errors.New("无法验证备份目录")
		}
		p.backup, err = regular(rec.Backup, rec.Before)
	}
	return p, err
}

// Rename keeps the track ID, search document and restore receipt together.
// Database changes remain private until both exclusive moves have succeeded.
func (s *Store) Rename(ctx context.Context, p RenamePlan) (err error) {
	s.write.Lock()
	defer s.write.Unlock()
	t, err := s.Track(p.ID)
	if err != nil {
		return err
	}
	if t.Path != p.From || t.Stamp != p.Stamp || p.original == nil {
		return media.ErrChanged
	}
	fresh, err := s.PlanRename(ctx, t, p.To)
	if err != nil {
		return err
	}
	if !os.SameFile(fresh.original, p.original) || (fresh.backup != nil) != (p.backup != nil) || p.backup != nil && !os.SameFile(fresh.backup, p.backup) {
		return media.ErrChanged
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE tracks SET path=? WHERE id=? AND path=? AND size=? AND modified=? AND NOT EXISTS(SELECT 1 FROM echo_links WHERE track_id=?)", p.To, t.ID, t.Path, t.Size, t.Modified, t.ID)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return media.ErrChanged
	}
	t.Path = p.To
	if s.fts {
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO names(rowid,words) VALUES(?,?)", t.ID, document(t)); err != nil {
			return err
		}
	}
	revert := func(src, dst string, identity os.FileInfo) {
		if err == nil {
			return
		}
		fi, e := os.Lstat(dst)
		if e == nil && !os.SameFile(identity, fi) {
			e = media.ErrChanged
		}
		if e == nil {
			e = moveNew(dst, src)
		}
		if e != nil {
			err = errors.Join(err, fmt.Errorf("回退失败，请核对 %s · %w", dst, e))
		}
	}
	if p.backup != nil {
		before, after := backupOf(p.From), backupOf(p.To)
		if res, err = tx.ExecContext(ctx, "UPDATE history SET path=?,backup=? WHERE path=? AND backup=?", p.To, after, p.From, before); err != nil {
			return err
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return media.ErrChanged
		}
		if err = moveNew(before, after); err != nil {
			return err
		}
		defer revert(before, after, p.backup)
		if moved, e := os.Lstat(after); e != nil || !os.SameFile(moved, p.backup) ||
			moved.Size() != p.backup.Size() || !moved.ModTime().Equal(p.backup.ModTime()) {
			return media.ErrChanged
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = moveNew(p.From, p.To); err != nil {
		return err
	}
	defer revert(p.From, p.To, p.original)
	fi, err := regular(p.To, p.Stamp)
	if err != nil || !os.SameFile(p.original, fi) {
		return media.ErrChanged
	}
	return tx.Commit()
}
