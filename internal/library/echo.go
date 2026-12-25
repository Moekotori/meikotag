package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"time"

	"meikotag/internal/echo"
	"meikotag/internal/media"
)

func (s *Store) ImportEcho(ctx context.Context, source echo.Source, scope echo.Scope, progress func(int)) (echo.Stats, error) {
	c, e := echo.Open(source)
	if e != nil {
		return echo.Stats{}, e
	}
	defer c.Close()
	batch := strconv.FormatInt(time.Now().UnixNano(), 36)
	var refs []echo.Ref
	var summaries []media.Summary
	count := 0
	flush := func() error {
		if len(refs) == 0 {
			return nil
		}
		if err := s.put(summaries, nil, refs, batch); err != nil {
			return err
		}
		count += len(refs)
		if progress != nil {
			progress(count)
		}
		refs = refs[:0]
		summaries = summaries[:0]
		return nil
	}
	stats, e := c.Stream(ctx, scope, func(item echo.Item) error {
		item.Summary.LibraryTitle = item.Summary.Title
		refs = append(refs, item.Ref)
		summaries = append(summaries, item.Summary)
		if len(refs) >= 384 {
			return flush()
		}
		return nil
	})
	if e == nil {
		e = flush()
	}
	if count != 0 {
		if err := s.SetPreference("echoBatch", batch); err != nil {
			return stats, err
		}
	}
	return stats, e
}
func (s *Store) EchoRefs(ctx context.Context, id int64) ([]echo.Ref, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT source,echo_id,raw_path FROM echo_links WHERE track_id=? ORDER BY batch DESC", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var refs []echo.Ref
	for rows.Next() {
		var r echo.Ref
		if err := rows.Scan(&r.Source, &r.ID, &r.RawPath); err != nil {
			return nil, err
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.selectionMu.RLock()
	session, ok := s.selection[id]
	s.selectionMu.RUnlock()
	if ok {
		for _, ref := range refs {
			if ref == session {
				return refs, nil
			}
		}
		refs = append(refs, session)
	}
	return refs, nil
}

// One worker owns one read-only connection at a time. Only handles are
// reused. Every track and write queue is queried again before committing.
type echoSession struct {
	c  *echo.Catalog
	fi os.FileInfo
}
type echoKey struct{}

func EchoSession(ctx context.Context) (context.Context, func()) {
	x := new(echoSession)
	return context.WithValue(ctx, echoKey{}, x), x.close
}
func (x *echoSession) close() {
	if x.c != nil {
		x.c.Close()
		x.c = nil
	}
}
func openLink(ctx context.Context, path string) (*echo.Catalog, func(), error) {
	x, _ := ctx.Value(echoKey{}).(*echoSession)
	if x == nil {
		c, e := echo.Open(echo.Source{Path: path})
		return c, func() {
			if c != nil {
				c.Close()
			}
		}, e
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if x.c == nil || x.c.Path != path || !os.SameFile(x.fi, fi) || !x.c.CurrentSchema(ctx) {
		x.close()
		x.c, err = echo.Open(echo.Source{Path: path})
		x.fi = fi
	}
	return x.c, func() {}, err
}
func (s *Store) EchoDetails(ctx context.Context, id int64) []echo.Detail {
	refs, e := s.EchoRefs(ctx, id)
	if e != nil {
		return nil
	}
	var out []echo.Detail
	for _, ref := range refs {
		c, release, err := openLink(ctx, ref.Source)
		d := echo.Detail{Ref: ref, Name: "ECHO"}
		if err == nil {
			d, err = c.Details(ctx, ref)
			release()
		}
		if err != nil {
			d.Warning = "无法读取关联的 ECHO 曲库 · " + err.Error()
		}
		out = append(out, d)
	}
	return out
}
func (s *Store) CheckEcho(ctx context.Context, id int64, path string) error {
	return s.checkEcho(ctx, id, path, false)
}

// CheckCompletion also covers tracks indexed before game folders were excluded.
func (s *Store) CheckCompletion(ctx context.Context, t media.Summary, folders *media.RhythmFolders) error {
	if folders == nil {
		folders = &media.RhythmFolders{}
	}
	if err := folders.Check(ctx, filepath.Dir(t.Path)); err != nil {
		return err
	}
	return s.checkEcho(ctx, t.ID, t.Path, true)
}

func (s *Store) checkEcho(ctx context.Context, id int64, path string, completion bool) error {
	refs, e := s.EchoRefs(ctx, id)
	if e != nil {
		return e
	}
	for _, ref := range refs {
		if !echo.SamePath(filepath.Clean(echo.Canonical(ref.RawPath)), filepath.Clean(path)) {
			return errors.New("关联的 ECHO 路径不匹配")
		}
		c, release, err := openLink(ctx, ref.Source)
		if err != nil {
			return fmt.Errorf("无法核对 ECHO 曲库 · %w", err)
		}
		if completion {
			err = c.CheckCompletion(ctx, ref)
		} else {
			err = c.Check(ctx, ref)
		}
		release()
		if err != nil {
			return err
		}
	}
	return nil
}
