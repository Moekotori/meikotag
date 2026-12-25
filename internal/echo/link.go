package echo

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"meikotag/internal/media"
)

// MatchLocal uses the unique path index. Never guess from a basename, tags
// or duration. Two different catalog entries for one file are ambiguous.
func (c *Catalog) MatchLocal(ctx context.Context, path string) (Ref, error) {
	return c.matchFile(ctx, path, false)
}

// MatchSelection also accepts a single manually opened rhythm track.
// The normal completion and write guards still enforce its restrictions.
func (c *Catalog) MatchSelection(ctx context.Context, path string) (Ref, error) {
	return c.matchFile(ctx, path, true)
}

func (c *Catalog) matchFile(ctx context.Context, path string, manual bool) (Ref, error) {
	if !filepath.IsAbs(path) || !media.Supported(path) || isCue(path, false) || isRemote(path, false) {
		return Ref{}, nil
	}
	extended := path
	if runtime.GOOS == "windows" {
		if rest, ok := strings.CutPrefix(path, `\\`); ok {
			extended = `\\?\UNC\` + rest
		} else {
			extended = `\\?\` + path
		}
	}
	remote, cue, hidden := c.statusColumns()
	q := `SELECT t.id,t.path,coalesce(t.file_size,0),coalesce(t.modified_ms,0) FROM tracks t
  WHERE t.path IN (?,?,?) AND NOT (` + remote + ") AND NOT (" + cue + ") AND NOT (" + hidden + ")"
	if !manual {
		q += " AND NOT (" + c.gameFlag() + ")"
	}
	q += " LIMIT 2"
	rows, err := c.db.QueryContext(ctx, q, path, filepath.ToSlash(path), extended)
	if err != nil {
		return Ref{}, err
	}
	defer rows.Close()
	var ref Ref
	var size, modified int64
	for rows.Next() {
		if ref.ID != "" {
			return Ref{}, nil
		}
		if err = rows.Scan(&ref.ID, &ref.RawPath, &size, &modified); err != nil {
			return Ref{}, err
		}
	}
	if err = rows.Err(); err != nil {
		return Ref{}, err
	}
	if ref.ID == "" || filepath.Clean(Canonical(ref.RawPath)) != path {
		return Ref{}, nil
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != size || size <= 0 || fi.ModTime().Round(time.Millisecond).UnixMilli() != modified {
		return Ref{}, nil
	}
	ref.Source = c.Path
	return ref, nil
}
