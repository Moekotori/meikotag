package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

// Hidden rows keep their original IDs, drafts, ECHO links and undo history.
const rhythmSchema = `
CREATE TABLE IF NOT EXISTS rhythm_hidden(track_id INTEGER PRIMARY KEY REFERENCES tracks(id) ON DELETE CASCADE);
INSERT OR IGNORE INTO prefs(k,v) SELECT 'rhythmVisibility','1' WHERE NOT EXISTS(SELECT 1 FROM tracks);
`

func (s *Store) hideRhythmPath(ctx context.Context, path string) error {
	prefix := strings.TrimRight(path, string(os.PathSeparator)) + string(os.PathSeparator)
	pattern := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(prefix) + "%"
	s.write.Lock()
	defer s.write.Unlock()
	_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO rhythm_hidden SELECT id FROM tracks WHERE path=? OR path LIKE ? ESCAPE '!'", path, pattern)
	return err
}

func (s *Store) hideRhythmFiles(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := make([]any, len(paths))
	for i, path := range paths {
		args[i] = path
	}
	q := "INSERT OR IGNORE INTO rhythm_hidden SELECT id FROM tracks WHERE path IN (?" + strings.Repeat(",?", len(paths)-1) + ")"
	s.write.Lock()
	defer s.write.Unlock()
	_, err := s.db.ExecContext(ctx, q, args...)
	return err
}

func (s *Store) hideLinkedGames(ctx context.Context) error {
	if s.Preference("hideEcho") == "true" {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT source FROM echo_links")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var src echo.Source
		if err := rows.Scan(&src.Path); err != nil {
			return err
		}
		c, err := echo.Open(src)
		if err != nil {
			continue // A disconnected external catalog must not block local browsing.
		}
		err = c.GamePaths(ctx, func(paths []string) error { return s.hideRhythmFiles(ctx, paths) })
		c.Close()
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

// PrepareIndex upgrades a pre-filter library once on the query worker.
// A zero total means the linked catalogs are still being checked.
func (s *Store) PrepareIndex(ctx context.Context, report func(checked, total int)) error {
	s.rhythmMu.Lock()
	defer s.rhythmMu.Unlock()
	if !s.legacyRhythm {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if report != nil {
		report(0, 0)
	}
	if err := s.hideLinkedGames(ctx); err != nil {
		return err
	}
	// The catalog and previous partial runs have already protected these
	// IDs. Only the remaining paths need to be checked on disk.
	var checked, total int
	if report != nil {
		if err := s.db.QueryRowContext(ctx, "SELECT n,(SELECT count(*) FROM rhythm_hidden) FROM totals WHERE single=1").Scan(&total, &checked); err != nil {
			return err
		}
		report(checked, total)
	}
	var folders media.RhythmFolders
	var cursor, lastDir string
	var game bool
	for {
		rows, err := s.db.QueryContext(ctx, "SELECT path FROM tracks WHERE path>? AND id NOT IN rhythm_hidden ORDER BY path LIMIT 512", cursor)
		if err != nil {
			return err
		}
		var paths []string
		for rows.Next() {
			if err := rows.Scan(&cursor); err != nil {
				rows.Close()
				return err
			}
			paths = append(paths, cursor)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		blocked := paths[:0]
		for _, path := range paths {
			if err := ctx.Err(); err != nil {
				return err
			}
			dir := filepath.Dir(path)
			if dir != lastDir {
				lastDir = dir
				if filepath.IsAbs(dir) {
					game = errors.Is(folders.Check(ctx, dir), media.ErrRhythmGame)
				} else {
					game = media.RhythmPath(dir)
				}
			}
			if game {
				blocked = append(blocked, path)
			}
		}
		if err := s.hideRhythmFiles(ctx, blocked); err != nil {
			return err
		}
		if report != nil && len(paths) > 0 {
			checked += len(paths)
			report(checked, total)
		}
		if len(paths) < 512 {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.SetPreference("rhythmVisibility", "1"); err != nil {
		return err
	}
	s.legacyRhythm = false
	return nil
}

// Only the explicitly opened file can be revealed. Never persist the exception.
func hiddenIDs(reveal int64) string {
	query := "SELECT track_id FROM rhythm_hidden"
	if reveal > 0 {
		query += " WHERE track_id<>" + strconv.FormatInt(reveal, 10)
	}
	return query
}

// Start from the sparse hidden IDs, even for a million-track library.
const statsQuery = `SELECT n-h.total,tags-h.tags_missing,lyrics-h.lyric_missing,cover-h.cover_missing,
 (SELECT count(*) FROM unavailable)-h.lost,
 EXISTS(SELECT 1 FROM tracks WHERE modified<0 AND (id=?1 OR id NOT IN rhythm_hidden)),h.total>0
 FROM totals CROSS JOIN (
  SELECT count(*) total,coalesce(sum(missing),0) tags_missing,coalesce(sum(1-lyrics),0) lyric_missing,
   coalesce(sum(1-cover),0) cover_missing,count(u.track_id) lost
  FROM rhythm_hidden r CROSS JOIN tracks t ON t.id=r.track_id
  LEFT JOIN unavailable u ON u.track_id=t.id WHERE r.track_id<>?1
 ) h WHERE single=1`
