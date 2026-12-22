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
	return x.filled == y.filled && x.revision == y.revision && x.onDisk == y.onDisk && x.stamp == y.stamp && x.patch.ChangeCover == y.patch.ChangeCover && bytes.Equal(x.patch.Cover, y.patch.Cover) && maps.EqualFunc(x.patch.Tags, y.patch.Tags, slices.Equal[[]string])
}
func (a *App) setDrafts(next changeset) {
	for id, d := range next {
		if d.patch.Empty() {
			delete(a.drafts, id)
			a.dirty.Delete(id)
		} else {
			d.onDisk = false
			a.drafts[id] = d
			a.dirty.Add(id)
		}
	}
	a.rememberDrafts(next)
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
	if n := len(a.past); n > 0 && typing != "" && len(next) == 1 && len(a.future) == 0 {
		prev := a.past[n-1]
		for id := range next {
			if _, ok := prev.after[id]; ok && prev.typing == typing && step.at.Sub(prev.at) < 900*time.Millisecond {
				step.before = prev.before
				a.past = slices.Delete(a.past, n-1, n)
				if sameDraft(step.before[id], next[id]) {
					a.setDrafts(next)
					return
				}
			}
		}
	}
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
		a.load(a.active.Peek())
	}
	if a.filter.Peek() == "dirty" {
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
	p := e.patch
	p.Tags = p.Tags.Copy()
	a.publish(changeset{id: {stamp: stamp, revision: revision, filled: profile, patch: p, hasLyrics: e.hasLyrics(), lyricsKnown: true}}, key)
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
func patchOn(r media.Record, existing, add media.Patch) draft {
	e := editor{record: r, patch: existing}
	e.patch.Tags = existing.Tags.Copy()
	for k, v := range add.Tags {
		e.changeField(k, v)
	}
	if add.ChangeCover {
		e.patch.ChangeCover = !r.SameCover(add.Cover) || len(add.Cover) == 0 && r.HasCover
		e.patch.Cover = nil
		if e.patch.ChangeCover {
			e.patch.Cover = add.Cover
		}
	}
	return draft{stamp: r.Stamp, revision: r.Revision, patch: e.patch, hasLyrics: e.hasLyrics(), lyricsKnown: true}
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
