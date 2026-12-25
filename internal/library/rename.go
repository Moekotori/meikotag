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
	Lyrics    []LyricMove
	Playlists []PlaylistChange
	Warning   string
	Err       error
	extraDir  string
	target    string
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
	fi, err := renameIdentity(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() != stamp.Size || fi.ModTime().UnixNano() != stamp.Modified {
		return nil, media.ErrChanged
	}
	return fi, nil
}

func renameIdentity(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	// Windows can otherwise resolve the file ID lazily at commit time,
	// after the previewed path has been replaced by a different file.
	if !fi.Mode().IsRegular() || !os.SameFile(fi, fi) {
		return nil, media.ErrChanged
	}
	return fi, nil
}
func backupOf(path string) string {
	return filepath.Join(filepath.Dir(path), media.BackupFolder, filepath.Base(path)+".bak")
}

func (s *Store) planAudio(ctx context.Context, t media.Summary, to string) (RenamePlan, error) {
	p := RenamePlan{ID: t.ID, From: t.Path, To: to, Stamp: t.Stamp, target: to}
	if pathKey(t.Path) == pathKey(to) {
		return p, errors.New("文件名没有变化或仅大小写不同")
	}
	if filepath.Clean(to) != to || filepath.Dir(to) != filepath.Dir(t.Path) || filepath.Ext(to) != filepath.Ext(t.Path) || !filepath.IsLocal(filepath.Base(to)) || strings.ContainsAny(filepath.Base(to), ":*?") {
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
	if err = s.db.QueryRowContext(ctx, occupiedPathSQL(), to, to).Scan(&occupied); err != nil {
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
		// A tag at the destination would hide the embedded metadata after
		// a move, even when there is no companion at the source.
		if p.External || r.EmbeddedFields() != "" {
			if e = checkDestination(media.TagPath(to)); e != nil {
				return p, e
			}
		}
		if p.External {
			fromTag, toTag = media.TagPath(t.Path), media.TagPath(to)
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

func (s *Store) Rename(ctx context.Context, p RenamePlan) error {
	return s.RenameBatch(ctx, []RenamePlan{p})
}

// All selected paths are one unit. In particular a playlist referring to ten
// selected tracks is replaced once, and a deselected track keeps its old URI.
func (s *Store) RenameBatch(ctx context.Context, selected []RenamePlan) (err error) {
	if len(selected) == 0 {
		return nil
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	s.write.Lock()
	defer s.write.Unlock()
	requests := make([]RenameRequest, len(selected))
	extra := selected[0].extraDir
	for i, p := range selected {
		if err = ctx.Err(); err != nil {
			return err
		}
		if p.Err != nil {
			return p.Err
		}
		t, e := s.Track(p.ID)
		if e != nil {
			return e
		}
		if t.Path != p.From || t.Stamp != p.Stamp || p.original != nil && p.target != p.To || p.extraDir != extra {
			return media.ErrChanged
		}
		requests[i] = RenameRequest{Track: t, To: p.To}
	}
	var staged []stagedList
	defer func() {
		for _, f := range staged {
			f.discard()
		}
	}()
	fresh, err := s.planRenames(ctx, requests, extra, selected, func(snapshot *listSnapshot, raw []byte) error {
		item, e := prepareList(snapshot, raw)
		if e == nil {
			staged = append(staged, item)
		}
		return e
	})
	if err != nil {
		return err
	}
	for i, p := range fresh {
		if p.Err != nil {
			return p.Err
		}
		if !sameRename(selected[i], p) {
			return fmt.Errorf("%s 的音频、歌词或歌单已变化，请重新预览 · %w", filepath.Base(p.From), media.ErrChanged)
		}
	}

	// All directory walks, parsing, staging and syncs finish before SQLite
	// acquires its write transaction.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, p := range fresh {
		if err = s.indexRename(ctx, tx, requests[i].Track, p); err != nil {
			return err
		}
	}
	var moved renameJournal
	defer func() {
		if err != nil {
			err = errors.Join(err, moved.rollback())
		}
	}()
	for _, p := range fresh {
		tagFrom, tagTo := p.From, p.To
		if p.External {
			tagFrom, tagTo = media.TagPath(p.From), media.TagPath(p.To)
		}
		if p.companion != nil {
			if err = moved.move(ctx, tagFrom, tagTo, p.companion); err != nil {
				return err
			}
			// A rename can change the sidecar's Windows change time even
			// when the bytes and last-write time are preserved.
			info, e := os.Lstat(tagTo)
			if e != nil {
				return e
			}
			identity, e := media.MoveIdentity(tagTo, info)
			if e != nil {
				return e
			}
			if identity != "" {
				if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO track_companions(track_id,identity) VALUES(?,?)", p.ID, identity); err != nil {
					return err
				}
			}
		}
		if p.backup != nil {
			if err = moved.move(ctx, backupOf(tagFrom), backupOf(tagTo), p.backup); err != nil {
				return err
			}
		}
		for _, side := range p.Lyrics {
			if err = moved.move(ctx, side.From, side.To, side.info); err != nil {
				return err
			}
		}
		if err = moved.move(ctx, p.From, p.To, p.original); err != nil {
			return err
		}
	}
	for _, f := range staged {
		if err = f.publish(ctx, &moved); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return tx.Commit()
}

func sameRename(a, b RenamePlan) bool {
	if a.External != b.External || a.Identity != b.Identity {
		return false
	}
	if a.original == nil {
		// Older persisted jobs can only attest to audio, tag and backup identities.
		return a.Identity[0] != "" && (b.companion == nil || a.Identity[1] != "") &&
			(b.backup == nil || a.Identity[2] != "") && len(a.Lyrics)+len(b.Lyrics)+len(a.Playlists)+len(b.Playlists) == 0 && a.Warning == b.Warning
	}
	if (a.companion == nil) != (b.companion == nil) || a.companion != nil && !sameFileAt(a.companion, b.companion) || a.Warning != b.Warning || !sameFileAt(a.original, b.original) || (a.backup != nil) != (b.backup != nil) ||
		a.backup != nil && !sameFileAt(a.backup, b.backup) || len(a.Lyrics) != len(b.Lyrics) || len(a.Playlists) != len(b.Playlists) {
		return false
	}
	for i, x := range a.Lyrics {
		y := b.Lyrics[i]
		if x.From != y.From || x.To != y.To || !sameFileAt(x.info, y.info) {
			return false
		}
	}
	for i, x := range a.Playlists {
		y := b.Playlists[i]
		if x.source == nil || x.Path != y.Path || x.Entries != y.Entries || x.source.hash != y.source.hash || !sameFileAt(x.source.info, y.source.info) {
			return false
		}
	}
	return true
}

func (s *Store) indexRename(ctx context.Context, tx *sql.Tx, t media.Summary, p RenamePlan) error {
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
	tagFrom, tagTo := p.From, p.To
	if p.External {
		tagFrom, tagTo = media.TagPath(p.From), media.TagPath(p.To)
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
	}
	return nil
}
