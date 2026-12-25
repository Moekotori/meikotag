package uiapp

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

// The selection owns the context through the editor's lifetime, including
// deferred artwork and companion lookups. Selecting the same ID again
// must also invalidate queued results from the previous read.
type trackLoader struct {
	slots     chan struct{}
	cancel    context.CancelFunc
	cached    *media.Record
	compareID int64
}

func (l *trackLoader) begin(parent context.Context, id int64) (context.Context, *media.Record) {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	cached := l.cached
	l.cached = nil
	if id == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(parent)
	l.cancel = cancel
	return ctx, cached
}

type trackLoad struct {
	id                                          int64
	pending                                     draft
	edited, withEcho                            bool
	record                                      media.Record
	receipt                                     media.Receipt
	details                                     []echo.Detail
	diskGallery, galleryLabel                   string
	galleryChanged                              bool
	counts                                      library.Counts
	updated, refreshed, provisional, reappeared bool
}

func (a *App) load(id int64) {
	if a.cell.Peek().id != id {
		a.cell.Set(cellTarget{})
	}
	a.thumbs.cancelActive()
	ctx, cached := a.loader.begin(a.ctx, id)
	resume := a.player.auditionID == id && id != 0
	a.player.reset()
	if resume {
		a.player.auditionID = id
	}
	complete := a.completion != nil && a.completion.single == id && id != 0
	if a.completion != nil && a.completion.single != 0 {
		if !complete {
			a.answerEcho(false)
		}
		a.completion = nil
	}

	a.releaseDraftPayload()
	a.current.Set(nil)
	a.failure.Set("")
	if id == 0 {
		return
	}
	d, edited := a.drafts[id]
	result := &trackLoad{id: id, pending: d, edited: edited, withEcho: !a.hideEcho.Peek()}
	go func() {
		select {
		case <-ctx.Done():
			return
		case a.loader.slots <- struct{}{}:
		}
		defer func() { <-a.loader.slots }()
		err := result.read(ctx, a.db, cached)
		if ctx.Err() == nil {
			a.c.Post(func() {
				if ctx.Err() == nil && a.active.Peek() == id {
					a.finishLoad(ctx, result, complete, err)
				}
			})
		}
	}()
}

// Retain list labels but release large recovered text and cover buffers
// as soon as their editor goes away. Re-open from the durable journal.
func (a *App) releaseDraftPayload() {
	if previous := a.current.Peek(); previous != nil {
		key := previous.record.ID
		if old := a.drafts[key]; old.onDisk {
			small := media.Tags{}
			for _, k := range []string{"TITLE", "ARTIST", "ALBUM"} {
				if v, ok := old.patch.Tags[k]; ok {
					small[k] = v
				}
			}
			old.patch = media.Patch{Tags: small}
			a.drafts[key] = old
		}
	}
}

func (l *trackLoad) read(ctx context.Context, db *library.Store, cached *media.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t, err := db.Track(l.id)
	if err != nil {
		return err
	}
	if l.pending.onDisk {
		l.pending, err = readDraft(ctx, db, l.id)
		if err != nil {
			return err
		}
		l.pending.onDisk = true
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	l.record, err = readSelectedTrack(t, cached)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && t.ID != 0 && db.MarkMissing(ctx, []int64{l.id}, true) == nil {
			l.refreshCounts(ctx, db)
		}
		return err
	}
	r := &l.record
	r.ID, r.LibraryTitle = l.id, t.LibraryTitle
	if pending := l.pending.patch; pending.Pictures != nil && r.CanManagePictures() {
		// Only a full-gallery draft needs to compare the other frames. Do
		// this on the loader and retain just the digest and the label.
		pictures, err := media.ReadPictures(ctx, *r)
		if err != nil {
			return err
		}
		l.diskGallery = pictures.Origin()
		l.galleryChanged = l.diskGallery != pending.PictureBase
		if len(pictures) > 0 {
			l.galleryLabel = gallerySummary(pictures)
		}
	}
	if db.IsMissing(ctx, l.id) {
		l.reappeared = db.MarkMissing(ctx, []int64{l.id}, false) == nil
	}
	if receipt, ok := db.Receipt(t.Path); ok && receipt.After == r.Stamp {
		l.receipt = receipt
	}
	if ctx.Err() == nil && l.withEcho {
		l.details = db.EchoDetails(ctx, l.id)
	}
	if ctx.Err() == nil && (t.Stamp != r.Stamp || t.FileKey != r.FileKey || t.CompanionKey != r.CompanionKey || t.HasLyrics != r.HasLyrics || t.Title != r.Title || t.Artist != r.Artist || t.Album != r.Album || t.HasCover != r.HasCover) {
		l.updated = db.UpdateProbe(ctx, t, r.Summary) == nil
		if l.updated {
			l.refreshCounts(ctx, db)
		}
	}
	return ctx.Err()
}

func (l *trackLoad) refreshCounts(ctx context.Context, db *library.Store) {
	var err error
	l.counts, l.provisional, err = db.Statistics(ctx)
	l.refreshed = err == nil
}

// The disk identity can change after a scan or save and before selection.
func readSelectedTrack(t media.Summary, cached *media.Record) (media.Record, error) {
	if cached != nil && cached.ID == t.ID && cached.Path == t.Path && cached.Stamp == t.Stamp {
		if stamp, err := media.FileStamp(t.Path); err == nil && stamp == cached.Stamp {
			if token := cached.CacheToken(); !media.MayHaveCompanion(t.Path) && (token == "" || media.SameToken(t.Path, token)) {
				return *cached, nil
			}
		}
	}
	return media.Read(t.Path)
}

func (a *App) finishLoad(ctx context.Context, result *trackLoad, complete bool, err error) {
	id := result.id
	if err != nil {
		if complete {
			a.answerEcho(false)
		}
		if result.refreshed {
			a.setCounts(result.counts)
		}
		a.player.auditionID = 0
		a.failure.Set(err.Error())
		if a.recovering != nil && a.recovering.TrackID == id {
			a.openRecovered(a.recovering, nil)
		}
		return
	}
	if result.reappeared {
		a.refresh(0, false)
	}
	e := a.installEditor(ctx, result)
	if complete {
		if !e.stale {
			a.startMatch(match.All)
		}
		a.answerEcho(!e.stale && a.popMatch.Peek() != nil)
	}
	if !result.withEcho && !a.hideEcho.Peek() {
		a.reloadEchoDetails(e)
	}
	if a.loader.compareID == id {
		a.loader.compareID = 0
		if e.stale {
			a.conflict.Set(e)
		}
	}
	if a.recovering != nil && a.recovering.TrackID == id {
		a.openRecovered(a.recovering, e)
	}
	if a.player.auditionID == id {
		a.player.auditionID = 0
		if a.studio.Peek() == nil {
			a.player.toggle()
		}
	}
	if result.updated {
		if result.refreshed && result.counts.All == a.counts.Peek().All {
			a.setCounts(result.counts)
			a.snapshots.Set(result.provisional)
		}
		for _, pg := range a.pages {
			m := pg.data.Peek()
			if _, ok := m[id]; ok {
				m[id] = result.record.Summary
				pg.data.Set(m)
			}
		}
	}
	if !result.record.HasCover {
		a.loadFolderCover(ctx, e)
	}
}

func (a *App) installEditor(ctx context.Context, result *trackLoad) *editor {
	id, d, r := result.id, result.pending, result.record
	if header, ok := a.drafts[id]; ok && header.onDisk {
		header.stamp, header.revision = d.stamp, d.revision
		a.drafts[id] = header
	}
	mutable := d.patch
	mutable.Tags = d.patch.Tags.Copy()
	replaced := d.view != nil && (d.view.Track.Path != r.Path ||
		d.view.Track.FileKey != "" && d.view.Track.FileKey != r.FileKey)
	e := &editor{
		record: r, patch: mutable, version: ui.NewSignal(0), fields: ui.NewSignal(0),
		cover: ui.NewSignal[*ui.Bitmap](nil), receipt: result.receipt, sidecars: ui.NewSignalFunc([]string(nil), nil),
		diskGallery: result.diskGallery, galleryLabel: result.galleryLabel,
		stale: result.edited && (replaced || result.galleryChanged || d.stamp != r.Stamp || d.revision != "" && d.revision != r.Revision),
	}
	e.lyricsOnly = id == a.rhythmID
	e.sidecarCtx = ctx
	e.lyricKey = ui.NewSignal(e.lyricLane(a.mode.Peek() == simpleMode || a.focusLyrics.Peek() == id))
	if !a.hideEcho.Peek() {
		e.echo = result.details
	}
	if result.edited && !d.lyricsKnown {
		d.hasLyrics, d.lyricsKnown = e.hasLyrics(), true
		a.replaceDraft(id, d.projected(r.Summary))
	}
	a.thumbs.showActive(e)
	a.current.Set(e)
	return e
}

func (a *App) loadFolderCover(ctx context.Context, e *editor) {
	path := e.record.Path
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(160 * time.Millisecond):
		}
		if pic, err := organize.FolderCover(ctx, path); err == nil && ctx.Err() == nil {
			a.c.Post(func() {
				if a.current.Peek() == e && ctx.Err() == nil {
					e.external = pic
					if !e.patch.ChangeCover {
						a.thumbs.showActive(e)
					}
				}
			})
		}
	}()
}
