package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/lyrics"
)

type workbenchCopy struct {
	library.Recovery
	Book                *lyrics.Sheet
	Raw, Encoding, Mode string
	Row, Word           int
}
type workbenchData struct {
	Document            json.RawMessage
	Raw, Encoding, Mode string
	Row, Word           int
}

type draftJournal struct {
	store      *library.Store
	mu, writer sync.Mutex
	pending    map[int64]library.TableChange
	desk       *workbenchCopy
	timer      *time.Timer
	notify     func(error)
}

func (j *draftJournal) schedule(delay time.Duration) {
	if j.timer != nil {
		if delay == 0 {
			j.timer.Reset(0)
		}
		return
	}
	j.timer = time.AfterFunc(delay, func() {
		if e := j.flush(); e != nil && j.notify != nil {
			j.notify(e)
		}
	})
}

// Keep one undo step together, even if another flush was already scheduled.
// Published patches are immutable. Only the live editor owns a mutable map.
func (j *draftJournal) queue(changes changeset) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.pending == nil {
		j.pending = make(map[int64]library.TableChange, len(changes))
	}
	for id, d := range changes {
		change := library.TableChange{ID: id, Stamp: d.stamp, Revision: d.revision, Profile: d.filled, Patch: d.patch}
		if d.view != nil {
			change.Path, change.FileKey = d.view.Track.Path, d.view.Track.FileKey
		}
		j.pending[id] = change
	}
	delay := 250 * time.Millisecond
	if len(j.pending) >= 128 {
		delay = 0
	}
	j.schedule(delay)
}
func (j *draftJournal) workbench(snapshot *workbenchCopy) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.desk = snapshot
	j.schedule(10 * time.Millisecond)
}
func (j *draftJournal) flush() error {
	if j == nil {
		return nil
	}
	j.writer.Lock()
	defer j.writer.Unlock()
	j.mu.Lock()
	if j.timer != nil {
		j.timer.Stop()
		j.timer = nil
	}
	changes, desk := j.pending, j.desk
	j.pending, j.desk = nil, nil
	j.mu.Unlock()
	if len(changes) == 0 && desk == nil {
		return nil
	}
	var sheet *library.Recovery
	var err error
	if desk != nil {
		sheet = &desk.Recovery
		if desk.Book != nil {
			var raw []byte
			raw, err = desk.Book.Snapshot()
			if err == nil {
				sheet.Data, err = json.Marshal(workbenchData{raw, desk.Raw, desk.Encoding, desk.Mode, desk.Row, desk.Word})
			}
		}
	}
	if err == nil {
		err = j.store.StoreEdits(changes, sheet)
	}
	if err != nil {
		j.mu.Lock()
		if j.pending == nil {
			j.pending = make(map[int64]library.TableChange)
		}
		for id, c := range changes {
			if _, ok := j.pending[id]; !ok {
				j.pending[id] = c
			}
		}
		if j.desk == nil {
			j.desk = desk
		}
		j.mu.Unlock()
		return fmt.Errorf("草稿未能保存到本机 · %w", err)
	}
	return nil
}
func (j *draftJournal) discard() error {
	j.writer.Lock()
	defer j.writer.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if e := j.store.DiscardEdits(); e != nil {
		return e
	}
	if j.timer != nil {
		j.timer.Stop()
		j.timer = nil
	}
	j.pending, j.desk = nil, nil
	return nil
}
func (a *App) rememberDrafts(changes changeset) {
	a.draftSeq++
	if a.journal != nil {
		a.journal.queue(changes)
	}
}
func readDraft(ctx context.Context, db *library.Store, id int64) (draft, error) {
	c, e := db.ReadDraft(ctx, id)
	return draft{stamp: c.Stamp, revision: c.Revision, filled: c.Profile, patch: c.Patch}, e
}
func (a *App) finishEdits(discard bool) {
	if d := a.studio.Peek(); d != nil {
		d.stopSnapshot()
		if !discard && d.changed() {
			d.snapshot()
		}
	}
	a.writing.Set(true)
	go func() {
		var err error
		if discard {
			err = a.journal.discard()
		} else {
			err = a.journal.flush()
		}
		a.c.Post(func() {
			a.writing.Set(false)
			if err != nil {
				a.notice(err)
				return
			}
			a.allowClose = true
			if a.win != nil {
				a.win.Close()
			}
		})
	}()
}

func (d *lyricDesk) stopSnapshot() {
	if d.cancelSnapshot != nil {
		d.cancelSnapshot()
		d.cancelSnapshot = nil
	}
}
func (d *lyricDesk) scheduleSnapshot() {
	if d.a == nil || d.a.journal == nil || d.a.c == nil {
		return
	}
	if d.cancelSnapshot != nil {
		return
	}
	delay := 600 * time.Millisecond
	if len(d.book.Cues) > 12000 {
		delay = 2 * time.Second
	}
	d.cancelSnapshot = d.a.c.After(delay, func() {
		d.cancelSnapshot = nil
		if d.a.studio.Peek() == d {
			if d.changed() {
				d.snapshot()
			} else {
				d.clearSnapshot()
			}
		}
	})
}
func (d *lyricDesk) snapshot() {
	w := &workbenchCopy{Book: d.book.Frozen(), Mode: d.mode.Peek(), Row: d.current.Peek(), Word: d.word.Peek()}
	w.Path = d.sourcePath()
	if d.file != nil {
		w.Encoding, w.Raw = d.file.encoding, d.file.raw
	} else {
		w.TrackID = d.e.record.ID
		w.Revision = d.e.record.Revision
	}
	d.a.journal.workbench(w)
}
func (d *lyricDesk) clearSnapshot() {
	d.stopSnapshot()
	if d.a.journal != nil {
		d.a.journal.workbench(&workbenchCopy{})
		d.a.recoveryReady.Set(false)
	}
}

func (a *App) activateDesk(d *lyricDesk) {
	if !a.recoveryReady.Peek() {
		a.studio.Set(d)
		return
	}
	a.ask("放弃上次未恢复的歌词编辑？", "打开新的工作台将替换上次的恢复记录。也可先取消，在曲库操作中选择恢复歌词工作台。", "放弃并打开", func() {
		if a.studio.Peek() != nil || d.e != nil && a.current.Peek() != d.e {
			return
		}
		d.clearSnapshot()
		a.studio.Set(d)
	})
}
func (a *App) restoreWorkbench() {
	if a.studio.Peek() != nil || !a.canWrite() {
		return
	}
	go func() {
		rec, err := a.db.Recovery(a.ctx)
		var info workbenchData
		var book *lyrics.Sheet
		if err == nil {
			err = json.Unmarshal(rec.Data, &info)
		}
		if err == nil {
			book, err = lyrics.RestoreSheet(info.Document)
		}
		rec.Data = nil
		w := &workbenchCopy{Recovery: rec, Book: book, Raw: info.Raw, Encoding: info.Encoding, Row: info.Row, Word: info.Word, Mode: info.Mode}
		if err == nil && rec.TrackID != 0 {
			t, e := a.db.Track(rec.TrackID)
			if e != nil || t.Path != rec.Path {
				w.TrackID = 0
			}
		}
		a.c.Post(func() {
			if err != nil {
				a.notice(err)
				return
			}
			if a.studio.Peek() != nil || !a.canWrite() {
				return
			}
			if w.TrackID == 0 {
				a.openRecovered(w, nil)
				return
			}
			if e := a.current.Peek(); e != nil && w.TrackID == e.record.ID {
				a.openRecovered(w, e)
				return
			}
			a.recovering = w
			a.filter.Set("all")
			a.search.Set("")
			a.revealTarget = w.TrackID
			a.refresh(0, false)
			if a.active.Peek() == w.TrackID {
				a.load(w.TrackID)
			} else {
				a.active.Set(w.TrackID)
			}
		})
	}()
}
func (a *App) openRecovered(w *workbenchCopy, e *editor) {
	a.recovering = nil
	if w.Book == nil || len(w.Book.Cues) == 0 {
		a.notice(errors.New("歌词工作台没有可恢复的内容"))
		return
	}
	if e != nil && (e.stale || e.record.Path != w.Path || e.record.Revision != w.Revision || !w.Book.SameLyrics(e.allTags())) {
		e = nil
	}
	d := newDesk(a, e, w.Book)
	d.revision, d.serial = 1, 1
	if e == nil {
		d.file = &lyricFile{path: w.Path, encoding: w.Encoding, raw: w.Raw, reference: ui.NewSignal[*editor](nil)}
		a.player.reset()
		if w.Revision != "" {
			a.c.Toast("原音频或草稿已变动，已恢复为独立歌词。请另存后核对。")
		}
	} else {
		d.initial = e.fields.Peek()
	}
	d.current.Set(min(max(0, w.Row), len(w.Book.Cues)-1))
	d.word.Set(min(max(0, w.Word), max(0, len(d.selected().Words)-1)))
	if w.Mode == "word" {
		d.mode.Set("word")
	}
	d.reindex()
	a.studio.Set(d)
	a.recoveryReady.Set(false)
	a.c.Post(func() {
		if a.studio.Peek() == d {
			d.visible(d.current.Peek())
		}
	})
}
