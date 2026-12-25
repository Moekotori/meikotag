package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"meikotag/internal/media"
)

// ExecuteArchive accepts only a preview created by this store, and never
// writes a draft into a copied file. All decoding and bulk I/O is outside
// the short index transaction.
func (s *Store) ExecuteArchive(ctx context.Context, p *ArchivePlan, progress func(int, int)) error {
	if !p.Ready() || p.store != s {
		return errors.New("请先解决归档预览中的问题")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.archiveLease(ctx, func(c *sql.Conn) (err error) {
		var pending bool
		if err = c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM archive_pending)").Scan(&pending); err != nil {
			return err
		}
		if pending {
			return errors.New("请先恢复上次中断的归档")
		}
		if err = p.recheck(ctx); err != nil {
			return err
		}
		j := newArchiveJob(p)
		if err = j.reserve(ctx); err != nil {
			return errors.Join(err, j.discardTemps())
		}
		if err = j.persist(ctx, c); err != nil {
			return errors.Join(err, j.discardTemps())
		}
		defer func() {
			if err != nil {
				if _, e := recoverArchive(context.Background(), c); e != nil {
					err = errors.Join(err, fmt.Errorf("有归档项目待恢复 · %w", e))
				}
			}
		}()
		for i, v := range p.files {
			if err = j.stage(ctx, i); err != nil {
				return fmt.Errorf("%s · %s · %w", v.kind, v.from, err)
			}
			if progress != nil {
				progress(i+1, len(p.files))
			}
		}
		if err = p.recheck(ctx); err != nil {
			return err
		}
		j.order()
		if err = j.validate(); err != nil {
			return err
		}
		if err = j.persist(ctx, c); err != nil {
			return err
		}
		return j.commit(ctx, c)
	})
}
func (j *archiveJob) commit(ctx context.Context, c *sql.Conn) error {
	p := j.plan
	s := p.store
	s.write.Lock()
	defer s.write.Unlock()
	s.selectionMu.RLock()
	defer s.selectionMu.RUnlock()
	tx, e := c.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	// Take the write lock and establish ownership before any rename. If
	// this transaction rolls back, the journal automatically becomes live.
	if e = changedArchive(tx.ExecContext(ctx, "DELETE FROM archive_pending WHERE single=1 AND job=?", j.ID)); e != nil {
		return e
	}
	backups := map[int]os.FileInfo{}
	sides := map[int]bool{}
	for _, f := range p.files {
		switch f.kind {
		case archiveBackup:
			backups[f.row] = f.info
		case archiveCompanion:
			sides[f.row] = true
		}
	}
	for i, v := range p.targets {
		t := v.Track
		var version int64
		if e = tx.QueryRowContext(ctx, editQuery, t.ID).Scan(&version); e != nil {
			return e
		}
		if version != p.versions[i] || s.edits != nil && version != s.edits[t.ID] {
			return ErrEditChanged
		}
		var used bool
		if e = tx.QueryRowContext(ctx, occupiedPathSQL(), v.To, v.To).Scan(&used); e != nil {
			return e
		}
		if used {
			return fmt.Errorf("目标已有曲库索引或恢复记录 · %s", v.To)
		}
		if !p.move {
			continue
		}
		if _, ok := s.selection[t.ID]; ok {
			return fmt.Errorf("已关联 ECHO · %s", t.Path)
		}
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM index_repairs WHERE track_id=?) OR EXISTS(SELECT 1 FROM lyric_recovery WHERE track_id=?)", t.ID, t.ID).Scan(&used); e != nil {
			return e
		}
		if used {
			return media.ErrChanged
		}
		rec := p.backup[t.ID]
		plan := RenamePlan{ID: t.ID, From: t.Path, To: v.To, Stamp: t.Stamp, backup: backups[i], External: rec.SidecarBackup()}
		if e = s.indexRename(ctx, tx, t, plan); e != nil {
			return e
		}
	}
	for i := range j.Steps {
		if e = j.publish(ctx, &j.Steps[i]); e != nil {
			return e
		}
	}
	// A companion can change identity on rename. Read the new keys from
	// the published paths, and retain the original track IDs and revisions.
	for i, v := range p.targets {
		t := v.Track
		if !sides[i] {
			if e = checkDestination(media.TagPath(v.To)); e != nil {
				return e
			}
		}
		if !p.move {
			continue
		}
		t.Path = v.To
		info, e := regular(t.Path, t.Stamp)
		if e != nil {
			return e
		}
		t.FileKey, _, e = media.MoveKeys(t.Path, info)
		if e != nil || t.FileKey == "" {
			return media.ErrChanged
		}
		t.CompanionKey = ""
		if sides[i] {
			path := media.TagPath(t.Path)
			st, e := renameIdentity(path)
			if e != nil {
				return e
			}
			_, t.CompanionKey, e = media.MoveKeys(path, st)
			if e != nil {
				return e
			}
		}
		if _, e = tx.ExecContext(ctx, "UPDATE tracks SET file_key=? WHERE id=? AND path=?", fileKeyArg(t.FileKey), t.ID, t.Path); e != nil {
			return e
		}
		if e = recordCompanion(tx, t); e != nil {
			return e
		}
	}
	if e = j.verifyPublished(ctx); e != nil {
		return e
	}
	return tx.Commit()
}

func (p *ArchivePlan) BackupExample() string {
	if p == nil || !p.move || len(p.targets) == 0 {
		return ""
	}
	return filepath.Join(filepath.Dir(p.targets[0].Track.Path), media.BackupFolder)
}
