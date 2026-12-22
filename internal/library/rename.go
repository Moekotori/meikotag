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
	ID        int64
	From, To  string
	Stamp     media.Stamp
	original  os.FileInfo
	backup    os.FileInfo
	companion os.FileInfo
	// Persist identities for a restart. The live file handles themselves
	// deliberately never enter the job options.
	Identity [3]string
	External bool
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
	p.Identity[0], err = media.MoveIdentity(t.Path, p.original)
	if err != nil {
		return p, err
	}
	fromTag, toTag := t.Path, to
	if media.MayHaveCompanion(t.Path) {
		r, e := media.Read(t.Path)
		if e != nil {
			return p, e
		}
		p.External = r.ExternalTags()
		if p.External {
			fromTag, toTag = media.TagPath(t.Path), media.TagPath(to)
			if e = checkDestination(toTag); e != nil {
				return p, e
			}
			info, statErr := os.Lstat(fromTag)
			if statErr == nil {
				if !info.Mode().IsRegular() {
					return p, media.ErrChanged
				}
				p.companion = info
				p.Identity[1], err = media.MoveIdentity(fromTag, p.companion)
				if err != nil {
					return p, err
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return p, statErr
			}
		}
	}
	if err = checkDestination(backupOf(toTag)); err != nil {
		return p, err
	}
	rec, lookup := s.readReceipt(ctx, t.Path)
	switch {
	case errors.Is(lookup, sql.ErrNoRows):
		if _, e := os.Lstat(backupOf(fromTag)); !errors.Is(e, os.ErrNotExist) {
			if e != nil {
				return p, e
			}
			return p, errors.New("找到未登记的备份，无法确认归属，已保留原名")
		}
	case lookup != nil:
		return p, lookup
	default:
		if rec.Backup != backupOf(fromTag) || rec.After != t.Stamp {
			return p, errors.New("恢复记录已过期")
		}
		dir, e := os.Lstat(filepath.Dir(rec.Backup))
		if e != nil || !dir.IsDir() || dir.Mode()&os.ModeSymlink != 0 {
			return p, errors.New("无法验证备份目录")
		}
		if p.External {
			if p.companion == nil {
				return p, media.ErrChanged
			}
			p.backup, err = os.Lstat(rec.Backup)
			if err == nil && !p.backup.Mode().IsRegular() {
				return p, media.ErrChanged
			}
		} else {
			p.backup, err = regular(rec.Backup, rec.Before)
		}
		if err == nil {
			p.Identity[2], err = media.MoveIdentity(rec.Backup, p.backup)
		}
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
	if t.Path != p.From || t.Stamp != p.Stamp {
		return media.ErrChanged
	}
	fresh, err := s.PlanRename(ctx, t, p.To)
	if err != nil {
		return err
	}
	if p.External != fresh.External || p.Identity != fresh.Identity {
		return media.ErrChanged
	}
	if p.original == nil {
		// A deserialized plan has no live identities. Never infer a match from
		// the path, size and modification time alone.
		if p.Identity[0] == "" || fresh.companion != nil && p.Identity[1] == "" || fresh.backup != nil && p.Identity[2] == "" {
			return media.ErrChanged
		}
	} else {
		identical := func(a, b os.FileInfo) bool {
			return a == nil && b == nil || a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
		}
		if !identical(fresh.original, p.original) || !identical(fresh.companion, p.companion) || !identical(fresh.backup, p.backup) {
			return media.ErrChanged
		}
	}
	p = fresh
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
	tagFrom, tagTo := p.From, p.To
	if p.External {
		tagFrom, tagTo = media.TagPath(p.From), media.TagPath(p.To)
	}
	confirmMove := func(path string, expected os.FileInfo) error {
		moved, e := os.Lstat(path)
		if e != nil || !os.SameFile(moved, expected) || moved.Size() != expected.Size() || !moved.ModTime().Equal(expected.ModTime()) {
			return media.ErrChanged
		}
		return nil
	}
	if p.backup != nil {
		before, after := backupOf(tagFrom), backupOf(tagTo)
		// Change the parent key without leaving a dangling revision record, even
		// on databases created without an ON UPDATE cascade.
		if res, err = tx.ExecContext(ctx, "INSERT INTO history SELECT ?,?,before_size,before_mod,after_size,after_mod FROM history WHERE path=? AND backup=?", p.To, after, p.From, before); err != nil {
			return err
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return media.ErrChanged
		}
		if _, err = tx.ExecContext(ctx, "UPDATE history_versions SET path=? WHERE path=?", p.To, p.From); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM history WHERE path=?", p.From); err != nil {
			return err
		}
		if err = moveNew(before, after); err != nil {
			return err
		}
		defer revert(before, after, p.backup)
		if err = confirmMove(after, p.backup); err != nil {
			return err
		}
	}
	if p.companion != nil {
		if err = moveNew(tagFrom, tagTo); err != nil {
			return err
		}
		defer revert(tagFrom, tagTo, p.companion)
		if err = confirmMove(tagTo, p.companion); err != nil {
			return err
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
