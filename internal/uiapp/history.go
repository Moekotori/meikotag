package uiapp

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"time"

	"meikotag/internal/media"
)

// Published drafts are immutable. Editors own their own tag maps. Strings
// and original artwork are shared so an edit never copies image bytes.
type changeset map[int64]draft
type draftStep struct {
	before, after changeset
	typing        string
	at            time.Time
}

func sameDraft(x, y draft) bool {
	if x.onDisk && y.onDisk {
		return true
	}
	return x.filled == y.filled && x.revision == y.revision && x.onDisk == y.onDisk && x.stamp == y.stamp && x.patch.ChangeCover == y.patch.ChangeCover && bytes.Equal(x.patch.Cover, y.patch.Cover) && x.patch.PictureBase == y.patch.PictureBase && x.patch.Pictures.Equal(y.patch.Pictures) && maps.EqualFunc(x.patch.Tags, y.patch.Tags, slices.Equal[[]string])
}
func (a *App) setDrafts(next changeset) {
	for id, d := range next {
		d.onDisk = false
		a.replaceDraft(id, d)
	}
	a.rememberDrafts(next)
}

// Typing creates a private, single-track step. While that step is open
// only replace its endpoint, retaining the immutable starting snapshot.
func (a *App) continueTyping(id int64, key string, next draft) bool {
	n := len(a.past)
	if key == "" || n == 0 || len(a.future) != 0 {
		return false
	}
	prev := &a.past[n-1]
	if _, ok := prev.after[id]; !ok || prev.typing != key || len(prev.after) != 1 {
		return false
	}
	now := time.Now()
	if now.Sub(prev.at) >= 900*time.Millisecond {
		return false
	}
	if next.patch.Empty() {
		next = draft{}
	}
	if sameDraft(a.drafts[id], next) {
		return true
	}
	prev.after[id], prev.at = next, now
	a.setDrafts(prev.after)
	if sameDraft(prev.before[id], next) {
		a.past = slices.Delete(a.past, n-1, n)
	}
	return true
}

func (a *App) publish(next changeset, typing string) {
	old := changeset{}
	for id, d := range next {
		if d.patch.Empty() {
			d = draft{}
			next[id] = d
		}
		if sameDraft(a.drafts[id], d) {
			delete(next, id)
			continue
		}
		old[id] = a.drafts[id]
	}
	if len(next) == 0 {
		return
	}
	step := draftStep{old, next, typing, time.Now()}
	a.setDrafts(next)
	a.future = nil
	a.past = append(a.past, step)
	if len(a.past) > 50 {
		a.past = slices.Delete(a.past, 0, len(a.past)-50)
	}
}

// After a partial save keep undo for all unsaved tracks in the same step.
// Never let undo re-create an old draft against new file contents.
func (a *App) forgetHistory(ids []int64) {
	prune := func(steps []draftStep) []draftStep {
		return slices.DeleteFunc(steps, func(x draftStep) bool {
			for _, id := range ids {
				delete(x.before, id)
				delete(x.after, id)
			}
			return len(x.before) == 0
		})
	}
	a.past = prune(a.past)
	a.future = prune(a.future)
}
func (a *App) draftHistory(redo bool) {
	if !a.canWrite() || a.studio.Peek() != nil {
		return
	}
	src, dst := &a.past, &a.future
	verb := "撤销"
	if redo {
		src, dst = dst, src
		verb = "重做"
	}
	n := len(*src)
	if n == 0 {
		a.c.Toast("没有可以" + verb + "的修改")
		return
	}
	step := (*src)[n-1]
	*src = slices.Delete(*src, n-1, n)
	step.typing = ""
	*dst = append(*dst, step)
	changes := step.before
	if redo {
		changes = step.after
	}
	a.setDrafts(changes)
	a.refreshDrafts(changes)
	a.c.Toast(fmt.Sprintf("已%s %d 首歌曲的修改", verb, len(changes)))
}
func (a *App) refreshDrafts(changes changeset) {
	if _, ok := changes[a.active.Peek()]; ok {
		if e := a.current.Peek(); e != nil && e.record.ID == a.active.Peek() {
			a.loader.cached = &e.record
		}
		a.load(a.active.Peek())
	}
	if a.usesDrafts() {
		a.clearChecks()
		a.refresh(0, false)
	} else {
		a.epoch.Update(inc)
	}
}
func (a *App) changed(e *editor)                   { a.publishEditor(e, "") }
func (a *App) publishEditor(e *editor, key string) { a.publishProfile(e, key, "") }
func (a *App) publishProfile(e *editor, key, profile string) {
	id := e.record.ID
	stamp, revision := e.record.Stamp, e.record.Revision
	if e.stale {
		stamp, revision = a.drafts[id].stamp, a.drafts[id].revision
	}
	prev := a.drafts[id]
	next := draft{stamp: stamp, revision: revision, filled: profile, patch: e.patch, lyricsKnown: true}
	if key != "" && prev.lyricsKnown && prev.stamp == stamp {
		// Only this field changed. Reuse the other frozen value slices,
		// never the editor's writable slices or a mutable history map.
		next.patch.Tags = maps.Clone(prev.patch.Tags)
		if values, ok := e.patch.Tags[key]; ok {
			if next.patch.Tags == nil {
				next.patch.Tags = make(media.Tags, 1)
			}
			next.patch.Tags[key] = slices.Clone(values)
		} else {
			delete(next.patch.Tags, key)
		}
		next.hasLyrics = prev.hasLyrics
		if media.IsLyrics(key) {
			next.hasLyrics = e.hasLyrics()
		}
	} else {
		next.patch.Tags = e.patch.Tags.Copy()
		next.hasLyrics = e.hasLyrics()
	}
	if key != "" && key != "TITLE" && key != "ARTIST" && key != "ALBUM" && prev.view != nil && prev.hasLyrics == next.hasLyrics && prev.stamp == stamp {
		next.view = prev.view
	} else {
		next = next.projected(e.record.Summary)
	}
	if !a.continueTyping(id, key, next) {
		a.publish(changeset{id: next}, key)
	}
	// Allow the user to finish the field that just satisfied a filter.
	if a.usesDrafts() {
		a.refreshOnLeave = id
	}
	e.fields.Update(inc)
}
func (e *editor) changeField(k string, values []string) {
	if slices.Equal(e.record.Tags[k], values) {
		delete(e.patch.Tags, k)
	} else {
		e.patch.Tags[k] = values
	}
}
func (a *App) set(e *editor, k string, values []string) {
	e.changeField(k, values)
	a.publishEditor(e, k)
}
func (e *editor) changeArtwork(add media.Patch) {
	if add.Pictures == nil && e.patch.Pictures != nil {
		add = e.patch.Pictures.ReplaceMain(add.Cover).Patch()
	}
	if len(add.Pictures) == 0 && !e.record.HasCover {
		add.Pictures = nil
	}
	if add.Pictures == nil {
		e.patch.PictureBase = ""
	} else if e.patch.Pictures == nil || e.patch.PictureBase == "" {
		e.patch.PictureBase = add.PictureBase
	}
	e.patch.Pictures = add.Pictures
	e.patch.ChangeCover = add.Pictures != nil || !bytes.Equal(add.Cover, e.record.Cover) || len(add.Cover) == 0 && e.record.HasCover
	e.patch.Cover = nil
	if e.patch.ChangeCover {
		e.patch.Cover = add.Cover
	}
}
func patchOn(r media.Record, existing, add media.Patch) draft {
	e := editor{record: r, patch: existing}
	e.patch.Tags = existing.Tags.Copy()
	for k, v := range add.Tags {
		e.changeField(k, v)
	}
	if add.ChangeCover {
		e.changeArtwork(add)
	}
	return draft{stamp: r.Stamp, revision: r.Revision, patch: e.patch, hasLyrics: e.hasLyrics(), lyricsKnown: true}.projected(r.Summary)
}
func (a *App) pruneSaved(ids *selection) {
	prune := func(steps []draftStep) []draftStep {
		return slices.DeleteFunc(steps, func(x draftStep) bool {
			for id := range x.before {
				if ids.PeekHas(id) {
					delete(x.before, id)
					delete(x.after, id)
				}
			}
			return len(x.before) == 0
		})
	}
	a.past = prune(a.past)
	a.future = prune(a.future)
}
