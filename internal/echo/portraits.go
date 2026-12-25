package echo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"meikotag/internal/media"
)

type PortraitProgress struct {
	Seen, Saved, Existing, Unmatched, Failed int
	LastError                                string
}

// Match echo-library's serde_json tuple (Source::Local, id). Go's default
// HTML escaping would silently break artist IDs containing '&', '<' or '>'.
func portraitStem(id string) string {
	var key bytes.Buffer
	enc := json.NewEncoder(&key)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([2]any{false, id})
	return fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSuffix(key.Bytes(), []byte{'\n'})))
}

func hasPortrait(root string, t portraitTarget) (bool, error) {
	for _, id := range []string{t.id, "album-artist:" + t.name} {
		stem := portraitStem(id)
		for _, path := range []string{filepath.Join(root, stem+".png"), filepath.Join(root, "workshop", stem+".jpg")} {
			if _, err := os.Lstat(path); err == nil {
				return true, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
	}
	return false, nil
}

// FillPortraits writes only missing ECHO artwork. No transaction or cursor
// remains open across online lookups. lookup must support concurrent calls.
// A non-nil selection never means "all".
func FillPortraits(ctx context.Context, src Source, scope Scope, paths iter.Seq2[string, error], lookup func(context.Context, string) ([]byte, error), notify func(PortraitProgress)) (PortraitProgress, error) {
	var p PortraitProgress
	original, err := identity(src.Path)
	if err != nil {
		return p, err
	}
	c, err := Open(src)
	if err != nil {
		return p, err
	}
	defer c.Close()
	query, err := c.portraitQuery(scope)
	if err != nil {
		return p, err
	}
	root := strings.TrimSuffix(src.Path, filepath.Ext(src.Path)) + ".artist-artwork"
	// Only lookups overlap. The owner of the cursor also serializes commits
	// and progress, retaining at most six pending or decoded images.
	const workers = 6
	ctx, cancel := context.WithCancel(ctx)
	var pool sync.WaitGroup
	defer func() { cancel(); pool.Wait() }()
	type result struct {
		t   portraitTarget
		png []byte
		err error
	}
	done := make(chan result, workers)
	pending := 0
	commit := func() error {
		var r result
		select {
		case <-ctx.Done():
			return ctx.Err()
		case r = <-done:
		}
		pending--
		t, png, err := r.t, r.png, r.err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			p.Failed++
			p.LastError = err.Error()
			return nil
		}
		if len(png) == 0 {
			p.Unmatched++
			return nil
		}
		err = query.savePortrait(ctx, original, root, t, png)
		if errors.Is(err, os.ErrExist) {
			p.Existing++
			return nil
		}
		if err != nil {
			return err
		}
		p.Saved++
		return nil
	}
	var last time.Time
	err = query.visit(ctx, paths, func(t portraitTarget) error {
		p.Seen++
		if notify != nil && time.Since(last) >= 200*time.Millisecond {
			notify(p)
			last = time.Now()
		}
		if t.id == "" || strings.TrimSpace(t.name) == "" || strings.ContainsAny(t.id+t.name, "\u2028\u2029") {
			p.Unmatched++
			return nil
		}
		found, err := hasPortrait(root, t)
		if err != nil {
			return err
		}
		if found {
			p.Existing++
			return nil
		}
		ok, err := query.current(ctx, t)
		if err != nil {
			return err
		}
		if !ok {
			p.Unmatched++
			return nil
		}
		if pending == workers {
			if err := commit(); err != nil {
				return err
			}
		}
		pending++
		pool.Go(func() {
			png, err := lookup(ctx, t.name)
			done <- result{t, png, err}
		})
		return nil
	})
	for err == nil && pending > 0 {
		err = commit()
	}
	return p, err
}

func (query portraitQuery) savePortrait(ctx context.Context, original os.FileInfo, root string, t portraitTarget, png []byte) error {
	if kind, cfg, e := media.CoverInfo(png); e != nil || kind != "image/png" || cfg.Width != cfg.Height || cfg.Width > 560 {
		return errors.New("艺人头像格式或尺寸无效")
	}
	if err := os.Mkdir(root, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	dir, err := os.Lstat(root)
	if err != nil || !dir.IsDir() || dir.Mode()&os.ModeSymlink != 0 {
		return errors.New("ECHO 头像目录不可用")
	}
	if !os.SameFile(dir, dir) {
		return media.ErrChanged
	}
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		now, err := os.Lstat(root)
		if err != nil || !now.IsDir() || !os.SameFile(dir, now) {
			return media.ErrChanged
		}
		current, err := identity(query.Path)
		if err != nil || !os.SameFile(original, current) || !query.CurrentSchema(ctx) {
			return errors.New("ECHO 曲库已更换，请重新选择")
		}
		ok, err := query.current(ctx, t)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("ECHO 艺人或选曲已变化，请重新补全")
		}
		found, err := hasPortrait(root, t)
		if err != nil {
			return err
		}
		if found {
			return os.ErrExist
		}
		return ctx.Err()
	}
	return media.ExportNewCover(ctx, filepath.Join(root, portraitStem(t.id)+".png"), png, guard)
}
