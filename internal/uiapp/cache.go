package uiapp

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"sync"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

const pageSize = 96

type page struct {
	data   *ui.Signal[map[int64]media.Summary]
	peers  map[int64]string
	last   time.Time
	cancel context.CancelFunc
}

func (p *page) release() {
	if p != nil && p.cancel != nil {
		p.cancel()
	}
}

func (a *App) pageFor(id int64, index int) *page {
	ids := a.ids.Peek()
	if index < 0 || index >= ids.Len() || ids.At(index) != id {
		index = ids.Index(id)
	}
	if index < 0 {
		return nil
	}
	start := index / pageSize * pageSize
	key := ids.At(start)
	if p := a.pages[key]; p != nil {
		p.last = time.Now()
		return p
	}
	if len(a.pages) >= 20 {
		var oldest int64
		now := time.Now()
		for k, v := range a.pages {
			if v.last.Before(now) {
				oldest = k
				now = v.last
			}
		}
		a.pages[oldest].release()
		delete(a.pages, oldest)
	}
	ctx, cancel := context.WithCancel(a.ctx)
	result := &page{data: ui.NewSignalFunc(map[int64]media.Summary(nil), nil), last: time.Now(), cancel: cancel}
	a.pages[key] = result
	batch := ids.Copy(start, min(ids.Len(), start+pageSize))
	go func() {
		defer cancel()
		rows, peers, err := a.db.DisplayPage(ctx, batch)
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if a.pages[key] != result {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			result.peers = peers
			result.data.Set(rows)
		})
	}()
	return result
}

// Only two title groups can change on a single save. Snapshot just their
// currently cached IDs on the window thread, then use the normal indexed
// cross-page lookup on the save worker.
func (a *App) affectedTitles(r media.Record, p media.Patch) []int64 {
	if _, changed := p.Tags["TITLE"]; !changed {
		return nil
	}
	old, next := first(r.Title, r.LibraryTitle), first(p.Tags.First("TITLE"), r.LibraryTitle)
	if old == next {
		return nil
	}
	ids := []int64{r.ID}
	for _, page := range a.pages {
		for id, row := range page.data.Peek() {
			if id == r.ID {
				continue
			}
			title := first(row.Title, row.LibraryTitle)
			if title != "" && (strings.EqualFold(title, old) || strings.EqualFold(title, next)) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func (a *App) refreshPeerPaths(ctx context.Context, ids []int64) (map[int64]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	result := make(map[int64]string, len(ids))
	for chunk := range slices.Chunk(ids, 512) {
		_, peers, err := a.db.DisplayPage(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for _, id := range chunk {
			result[id] = peers[id]
		}
	}
	return result, nil
}

// A single save in an unfiltered list usually changes neither membership
// nor ordering. Only reuse the page when both can be established locally.
func (a *App) updateSavedRow(next media.Summary, counts library.Counts, snapshots bool, peers map[int64]string) bool {
	if a.querying.Peek() || a.filter.Peek() != "all" || a.search.Peek() != "" || counts.All != a.ids.Peek().Len() {
		return false
	}
	for _, pg := range a.pages {
		rows := pg.data.Peek()
		old, ok := rows[next.ID]
		if !ok {
			continue
		}
		if old.Path != next.Path || !sameSortValue(a.sort.Peek(), old, next) {
			return false
		}
		if old.Title != next.Title && peers == nil {
			return false
		}
		rows[next.ID] = next
		if len(peers) > 0 {
			for _, page := range a.pages {
				data := page.data.Peek()
				touched := false
				for id := range data {
					if peer, ok := peers[id]; ok && page.peers[id] != peer {
						if peer == "" {
							delete(page.peers, id)
						} else {
							if page.peers == nil {
								page.peers = make(map[int64]string)
							}
							page.peers[id] = peer
						}
						touched = true
					}
				}
				if touched && page != pg {
					page.data.Set(data)
				}
			}
		}
		pg.data.Set(rows)
		a.setCounts(counts)
		a.snapshots.Set(snapshots)
		return true
	}
	return false
}

func sameSortValue(key string, old, next media.Summary) bool {
	switch key {
	case "":
		return true
	case "title":
		return old.Title == next.Title && old.LibraryTitle == next.LibraryTitle
	case "artist":
		return old.Artist == next.Artist
	case "album":
		return old.Album == next.Album
	case "format":
		return old.Format == next.Format
	case "duration":
		return old.Millis == next.Millis
	}
	return false
}

// A removed row's SQLite id can be reused by a different file.
type artKey struct {
	path      string
	stamp     media.Stamp
	companion string
}

func artworkKey(t media.Summary) artKey {
	return artKey{path: t.Path, stamp: t.Stamp, companion: t.CompanionKey}
}

// Keep enough resolution for the 79 DIP inspector at 200% scaling.
// Only the open cover tab needs the larger preview. Thirty-two shared
// images cost at most 4.5 MiB, no matter how large their files were.
const thumbEdge, thumbEntries = 192, 32

type cachedThumbnail struct {
	ptr     weak.Pointer[ui.Bitmap]
	missing bool
}

type artCache struct {
	a            *App
	live         map[artKey]cachedThumbnail
	fifo         []artKey
	pending      []*thumbnailRequest
	waiting      bool
	running      int
	activeSlot   chan struct{}
	activeCancel context.CancelFunc
	small        albumImages
}

// The file key avoids disk I/O when scrolling back. The content key also
// avoids decoding the same artwork repeatedly across an album, including
// concurrent misses in adjacent rows. Never retain original artwork bytes.
type albumImageEntry struct {
	hash   [32]byte
	side   int
	ready  chan struct{}
	bitmap *ui.Bitmap
}
type albumImages struct {
	mu     sync.Mutex
	images []*albumImageEntry
}

func (m *albumImages) decode(ctx context.Context, data []byte, side, limit int) *ui.Bitmap {
	if len(data) == 0 || len(data) > media.MaxCover || ctx.Err() != nil {
		return nil
	}
	hash := sha256.Sum256(data)
	m.mu.Lock()
	for _, img := range m.images {
		if img.hash == hash && img.side == side {
			m.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil
			case <-img.ready:
				return img.bitmap
			}
		}
	}
	next := &albumImageEntry{hash: hash, side: side, ready: make(chan struct{})}
	if len(m.images) >= limit {
		m.images = slices.Delete(m.images, 0, 1)
	}
	m.images = append(m.images, next)
	m.mu.Unlock()
	next.bitmap = decode(data, side)
	close(next.ready)
	return next.bitmap
}

func newArtCache(a *App) *artCache {
	return &artCache{a: a, live: map[artKey]cachedThumbnail{}, activeSlot: make(chan struct{}, 1)}
}

func (c *artCache) cancelActive() {
	if c.activeCancel != nil {
		c.activeCancel()
		c.activeCancel = nil
	}
}

// Editing tags never waits on image scaling. Keep a separate slot for
// the active track so list prefetch cannot queue in front of a selection.
func (c *artCache) showActive(e *editor) {
	c.cancelActive()
	key := artworkKey(e.record.Summary)
	original := !e.patch.ChangeCover
	data := e.art()
	if e.externalArt() {
		data = e.external.Data
		original = false
	}
	if len(data) == 0 {
		e.cover.Set(nil)
		return
	}
	if original {
		if b, ok := c.lookup(key); ok && b != nil {
			e.cover.Set(b)
			return
		}
	}
	e.cover.Set(nil)
	ctx, cancel := context.WithCancel(c.a.ctx)
	c.activeCancel = cancel
	go func() {
		select {
		case c.activeSlot <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-c.activeSlot }()
		b := c.small.decode(ctx, data, thumbEdge, thumbEntries)
		if ctx.Err() != nil {
			return
		}
		c.a.c.Post(func() {
			if ctx.Err() != nil || c.a.current.Peek() != e {
				return
			}
			if original {
				c.remember(key, b)
			}
			e.cover.Set(b)
		})
	}()
}

func (c *artCache) remember(k artKey, b *ui.Bitmap) {
	if _, ok := c.live[k]; !ok {
		if len(c.fifo) >= 144 {
			delete(c.live, c.fifo[0])
			c.fifo = c.fifo[1:]
		}
		c.fifo = append(c.fifo, k)
	}
	c.live[k] = cachedThumbnail{ptr: weak.Make(b), missing: b == nil}
}

func (c *artCache) lookup(k artKey) (*ui.Bitmap, bool) {
	entry, ok := c.live[k]
	b := entry.ptr.Value()
	return b, ok && (entry.missing || b != nil)
}

func (c *artCache) thumbnail(t media.Summary, size float32) {
	k := artworkKey(t)
	ui.DynamicOn(func() bool { return c.a.active.Get() == t.ID }, func(selected bool) {
		if !selected {
			c.inactiveThumbnail(t, k, size)
			return
		}
		// Selection already reads the whole record. Do not open the file
		// again for its list row, even if the first read is still pending.
		ui.Dynamic(func() {
			b, _ := c.lookup(k)
			if e := c.a.current.Get(); e != nil && e.record.ID == t.ID {
				b = e.cover.Get()
			}
			albumImage(b, size, 4)
		})
	})
}

func (c *artCache) inactiveThumbnail(t media.Summary, k artKey, size float32) {
	if !t.HasCover && t.Modified >= 0 {
		albumImage(nil, size, 3)
		return
	}
	if b, ok := c.lookup(k); ok {
		albumImage(b, size, 4)
		return
	}
	sig := ui.NewSignal[*ui.Bitmap](nil)
	ui.OnCleanup(c.enqueue(k, sig))
	ui.DynamicOn(sig.Get, func(b *ui.Bitmap) {
		view := albumImage(b, size, 4)
		if b != nil {
			view.Style(appear)
		}
	})
}
