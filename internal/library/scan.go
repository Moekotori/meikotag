package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"meikotag/internal/media"
)

type Progress struct {
	Seen, Stored, Skipped, Failed, Moved, Lost, Blocked int
	LastError, Path                                     string
	FirstID                                             int64
	ManualRhythm                                        bool
}
type candidate struct {
	id        int64
	path      string
	stamp     media.Stamp
	err       error
	listed    bool
	nativeDSF bool // a cached DSD container never needs an external tag probe
}
type answer struct {
	candidate
	track          media.Summary
	skipped, moved bool
}

func ignoredName(name string) bool {
	return strings.HasPrefix(name, ".meikotag-") || strings.HasPrefix(name, ".echo-tags-")
}

// Finder creates AppleDouble records next to files on external disks.
// Skip them and system trash only during discovery, never for an explicit path.
func desktopMetadata(entry fs.DirEntry) bool {
	name := entry.Name()
	if !strings.HasPrefix(name, ".") {
		return false
	}
	if !entry.IsDir() {
		return strings.HasPrefix(name, "._")
	}
	switch name {
	case ".Trashes", ".Trash", ".Spotlight-V100", ".fseventsd", ".TemporaryItems", ".AppleDouble":
		return true
	}
	if id, ok := strings.CutPrefix(name, ".Trash-"); ok && id != "" {
		for _, r := range id {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// enumerate emits bounded batches even when a single directory holds a
// million files. No sorting, following symlinks or list of all paths.
func enumerate(ctx context.Context, path string, entry fs.DirEntry, ch chan<- candidate, folders *media.RhythmFolders) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	send := func(c candidate) error {
		select {
		case ch <- c:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	explicit := entry == nil
	if explicit {
		fi, err := os.Lstat(path)
		if err != nil {
			return send(candidate{path: path, err: err})
		}
		entry = fs.FileInfoToDirEntry(fi)
		if err := folders.Check(ctx, filepath.Dir(path)); err != nil {
			return send(candidate{path: path, err: err})
		}
	}
	if entry.Type()&os.ModeSymlink != 0 || ignoredName(entry.Name()) || !explicit && desktopMetadata(entry) {
		return nil
	}
	if !entry.IsDir() {
		if !media.ScanCandidate(path, explicit) || !media.DiscImage(path) {
			return nil
		}
		fi, e := entry.Info()
		if e != nil {
			return send(candidate{path: path, err: e})
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		return send(candidate{path: path, stamp: media.Stamp{Size: fi.Size(), Modified: fi.ModTime().UnixNano()}})
	}
	if media.RhythmDirName(entry.Name()) {
		return send(candidate{path: path, err: media.ErrRhythmGame})
	}
	d, e := os.Open(path)
	if e != nil {
		return send(candidate{path: path, err: e})
	}
	// Never queue audio before checking the last chart in this directory.
	// Reuse the first page for small folders, reopen only large ones.
	files, e := d.ReadDir(256)
	if e != nil && !errors.Is(e, io.EOF) {
		d.Close()
		return send(candidate{path: path, err: e})
	}
	for _, file := range files {
		if !file.IsDir() && media.RhythmMarker(file.Name()) {
			d.Close()
			return send(candidate{path: path, err: media.ErrRhythmGame})
		}
	}
	if len(files) == 256 {
		e = media.CheckRhythmMarkers(ctx, d)
		d.Close()
		if e != nil {
			return send(candidate{path: path, err: e})
		}
		d, e = os.Open(path)
		if e != nil {
			return send(candidate{path: path, err: e})
		}
		files = nil
	}
	defer d.Close()
	for {
		for _, file := range files {
			if err := enumerate(ctx, filepath.Join(path, file.Name()), file, ch, folders); err != nil {
				return err
			}
		}
		if errors.Is(e, io.EOF) {
			return nil
		}
		if e != nil {
			return send(candidate{path: path, err: e})
		}
		files, e = d.ReadDir(256)
	}
}

// Scan reads paths and modification times, probes changed files in a small
// pool and commits one transaction per batch. Cancellation keeps committed
// batches and drops unfinished work. report runs on the scanner goroutine.
func (s *Store) Scan(ctx context.Context, paths []string, report func(Progress)) (Progress, error) {
	return s.scan(ctx, paths, nil, report)
}

// OpenForEdit reads an explicitly requested track once, returning its record
// directly to the editor. Directories and files that only support a summary
// still use Scan. No artwork or lyric data is stored in the library.
func (s *Store) OpenForEdit(ctx context.Context, paths []string, report func(Progress)) (Progress, *media.Record, error) {
	return s.openForEdit(ctx, paths, report, false)
}
func (s *Store) openForEdit(ctx context.Context, paths []string, report func(Progress), catalogGame bool) (Progress, *media.Record, error) {
	if err := ctx.Err(); err != nil {
		return Progress{}, nil, err
	}
	if path := singleAudioFile(paths); path != "" {
		var folders media.RhythmFolders
		err := folders.Check(ctx, filepath.Dir(path))
		game := errors.Is(err, media.ErrRhythmGame)
		if err != nil && !game {
			return Progress{}, nil, err
		}
		if r, err := media.Read(path); err == nil {
			return s.indexOpened(ctx, r, game || catalogGame)
		} else if game || catalogGame {
			return Progress{}, nil, err
		}
	}
	p, err := s.Scan(ctx, paths, report)
	return p, nil, err
}

func singleAudioFile(paths []string) string {
	if len(paths) != 1 || !media.Supported(paths[0]) {
		return ""
	}
	path, err := filepath.Abs(paths[0])
	if err != nil || ignoredName(filepath.Base(path)) {
		return ""
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return path
}

func (s *Store) indexOpened(ctx context.Context, r media.Record, game bool) (Progress, *media.Record, error) {
	p := Progress{Seen: 1, Path: r.Path, ManualRhythm: game}
	var stamp media.Stamp
	var hidden, linked bool
	var key, companion string
	err := s.db.QueryRowContext(ctx, "SELECT id,size,modified,echo_title,id IN rhythm_hidden,EXISTS(SELECT 1 FROM echo_links WHERE track_id=tracks.id),coalesce(file_key,''),coalesce((SELECT identity FROM track_companions WHERE track_id=tracks.id),'') FROM tracks WHERE path=?", r.Path).Scan(&r.ID, &stamp.Size, &stamp.Modified, &r.LibraryTitle, &hidden, &linked, &key, &companion)
	if err == nil {
		p.ManualRhythm = game || hidden || linked && errors.Is(s.checkEcho(ctx, r.ID, r.Path, true), media.ErrRhythmGame)
		if p.ManualRhythm && !hidden {
			if e := s.hideRhythmPath(ctx, r.Path); e != nil {
				return p, nil, e
			}
		}
	}
	if err == nil && stamp == r.Stamp && r.FileKey == key && r.CompanionKey == companion && !r.ExternalTags() && r.EmbeddedFields() == "" {
		if e := s.MarkMissing(ctx, []int64{r.ID}, false); e != nil {
			return p, nil, e
		}
		p.FirstID, p.Skipped = r.ID, 1
		return p, &r, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, nil, err
	}
	if canceled := ctx.Err(); canceled != nil {
		return p, nil, canceled
	}
	if errors.Is(err, sql.ErrNoRows) && !p.ManualRhythm {
		if moved, e := s.followMove(ctx, &r.Summary); e != nil {
			return p, nil, e
		} else if !moved && r.Path != p.Path {
			// Resolve edit restrictions, ECHO links and saved metadata under
			// the canonical row. A non-zero ID prevents a second move lookup.
			return s.indexOpened(ctx, r, game)
		} else if moved {
			p.Moved = 1
			p.Stored = 1
			p.FirstID = r.ID
			return p, &r, nil
		}
	}
	batch := []media.Summary{r.Summary}
	if err = s.putTracks(batch, nil, nil, "", p.ManualRhythm); err != nil {
		return p, nil, err
	}
	r.Summary = batch[0]
	p.FirstID, p.Stored = r.ID, 1
	return p, &r, nil
}

// Recheck consults disk only for the songs in the requested result set.
// It does not enumerate siblings or import extra tracks from other folders.
func (s *Store) Recheck(ctx context.Context, ids []int64, report func(Progress)) (Progress, error) {
	return s.RecheckStream(ctx, slices.Values(ids), report)
}

func (s *Store) RecheckStream(ctx context.Context, ids iter.Seq[int64], report func(Progress)) (Progress, error) {
	return s.scan(ctx, nil, ids, report)
}
func blocks(ids iter.Seq[int64], limit int) iter.Seq[[]int64] {
	return func(yield func([]int64) bool) {
		if ids == nil {
			return
		}
		b := make([]int64, 0, limit)
		for id := range ids {
			b = append(b, id)
			if len(b) == limit {
				if !yield(b) {
					return
				}
				b = b[:0]
			}
		}
		if len(b) > 0 {
			yield(b)
		}
	}
}
func (s *Store) scan(ctx context.Context, paths []string, ids iter.Seq[int64], report func(Progress)) (Progress, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var p Progress
	// A single directory walk has unique paths and ignores symlinks. When
	// the library starts empty, every per-file lookup would be a miss.
	lookup := len(paths) > 0
	if len(paths) == 1 {
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tracks)").Scan(&lookup); err != nil {
			return p, err
		}
	}
	var seen seenFiles
	if lookup || ids != nil {
		seen = make(seenFiles)
	}
	var stat *sql.Stmt
	if lookup {
		var err error
		stat, err = s.db.PrepareContext(ctx, "SELECT id,size,modified,format='DSF' FROM tracks WHERE path=?")
		if err != nil {
			return p, err
		}
	}
	jobs := make(chan candidate, 128)
	done := make(chan answer, 128)
	fatal := make(chan error, 1)
	go func() {
		defer close(jobs)
		for batch := range blocks(ids, 384) {
			page, err := s.recheckPage(ctx, batch)
			if err != nil {
				fatal <- err
				return
			}
			for _, id := range batch {
				item, ok := page[id]
				if !ok {
					continue
				}
				select {
				case jobs <- item:
				case <-ctx.Done():
					return
				}
			}
		}
		var folders media.RhythmFolders
		for _, path := range paths {
			abs, e := filepath.Abs(path)
			if e == nil {
				if enumerate(ctx, abs, nil, jobs, &folders) != nil {
					return
				}
			}
		}
	}()
	var rechecked media.RhythmFolders
	probe := func(item candidate) answer {
		a := answer{candidate: item}
		if item.listed {
			a.track.ID = item.id
			if errors.Is(rechecked.Check(ctx, filepath.Dir(item.path)), media.ErrRhythmGame) {
				a.err = media.ErrRhythmGame
			} else if item.stamp.Modified >= 0 {
				current, e := media.FileStamp(item.path)
				a.err = e
				a.skipped = e == nil && current == item.stamp && (item.nativeDSF || !media.MayHaveCompanion(item.path))
			}
			if a.err == nil && !a.skipped {
				a.track, a.err = media.Probe(item.path)
			}
		} else if a.err == nil && stat == nil {
			a.track, a.err = media.Probe(item.path)
		} else if a.err == nil {
			var stamp media.Stamp
			err := stat.QueryRow(item.path).Scan(&a.track.ID, &stamp.Size, &stamp.Modified, &a.nativeDSF)
			switch {
			case err == nil && item.stamp == stamp && (a.nativeDSF || !media.MayHaveCompanion(item.path)):
				a.skipped = true
			case err != nil && !errors.Is(err, sql.ErrNoRows):
				a.err = err
			default:
				a.track, a.err = media.Probe(item.path)
				if errors.Is(err, sql.ErrNoRows) && a.err == nil {
					a.moved, a.err = s.followMove(ctx, &a.track)
					a.skipped = a.moved || a.track.ID != 0 && !media.MayHaveCompanion(a.track.Path)
				}
			}
		}
		return a
	}
	go func() {
		n := min(6, max(2, runtime.GOMAXPROCS(0)/2))
		if len(paths) > 1 {
			probeInOrder(ctx, n, jobs, done, probe)
		} else {
			var workers sync.WaitGroup
			for range n {
				workers.Go(func() {
					for item := range jobs {
						if ctx.Err() != nil {
							return
						}
						select {
						case done <- probe(item):
						case <-ctx.Done():
							return
						}
					}
				})
			}
			workers.Wait()
		}
		if stat != nil {
			stat.Close()
		}
		close(done)
	}()
	batch := make([]media.Summary, 0, 256)
	lost := make([]int64, 0, 256)
	var blocked []string
	flush := func() error {
		if err := s.hideRhythmFiles(ctx, blocked); err != nil {
			return err
		}
		blocked = blocked[:0]
		if len(lost) > 0 {
			if err := s.MarkMissing(ctx, lost, true); err != nil {
				return err
			}
			lost = lost[:0]
		}
		if len(batch) == 0 {
			return nil
		}
		if err := s.Put(batch); err != nil {
			return err
		}
		if p.FirstID == 0 {
			p.FirstID = batch[0].ID
		}
		for _, t := range batch {
			seen.mark(t.ID)
		}
		p.Stored += len(batch)
		batch = batch[:0]
		return nil
	}
	tick := time.NewTicker(240 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case e := <-fatal:
			return p, e
		case a, ok := <-done:
			if !ok {
				select {
				case e := <-fatal:
					return p, e
				default:
				}
				if ctx.Err() != nil {
					return p, ctx.Err()
				}
				if err := flush(); err != nil {
					return p, err
				}
				n, e := s.reconcile(ctx, paths, seen)
				p.Lost += n
				return p, e
			}
			if errors.Is(a.err, media.ErrRhythmGame) {
				if a.listed {
					blocked = append(blocked, a.path)
					if len(blocked) == 256 {
						if err := flush(); err != nil {
							return p, err
						}
					}
				} else if lookup {
					if err := s.hideRhythmPath(ctx, a.path); err != nil {
						return p, err
					}
				}
				p.Blocked++
				continue
			}
			p.Seen++
			p.Path = a.path
			switch {
			case a.skipped:
				seen.mark(a.track.ID)
				if a.moved {
					p.Moved++
					p.Stored++
				} else {
					p.Skipped++
				}
				if p.FirstID == 0 && len(batch) == 0 {
					p.FirstID = a.track.ID
				}
			case a.err != nil:
				if a.id != 0 && errors.Is(a.err, os.ErrNotExist) {
					lost = append(lost, a.id)
					p.Lost++
				}
				p.Failed++
				p.LastError = fmt.Sprintf("%s · %v", filepath.Base(a.path), a.err)
			default:
				batch = append(batch, a.track)
			}
			if len(lost) == cap(lost) || len(batch) == cap(batch) || p.Stored == 0 && len(batch) >= 16 {
				if err := flush(); err != nil {
					return p, err
				}
			}
		case <-tick.C:
			if err := flush(); err != nil {
				return p, err
			}
			if report != nil {
				report(p)
			}
		}
	}
}
