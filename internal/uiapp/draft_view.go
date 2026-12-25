package uiapp

import (
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func (d draft) projected(t media.Summary) draft {
	cover := t.HasCover
	if d.patch.ChangeCover {
		cover = len(d.patch.Cover) > 0
	}
	d.view = library.ProjectDraft(t, d.patch.Tags, d.hasLyrics, cover)
	return d
}

func (a *App) setCounts(base library.Counts) {
	a.diskCounts = base
	base.Missing = min(base.All, max(0, base.Missing+a.draftDelta.Missing))
	base.Lyrics = min(base.All, max(0, base.Lyrics+a.draftDelta.Lyrics))
	base.Cover = min(base.All, max(0, base.Cover+a.draftDelta.Cover))
	a.counts.Set(base)
}

func (a *App) adjustDraftCounts(before, after library.Counts) {
	a.draftDelta.Missing += after.Missing - before.Missing
	a.draftDelta.Lyrics += after.Lyrics - before.Lyrics
	a.draftDelta.Cover += after.Cover - before.Cover
}

// A manually opened game track becomes hidden again on leaving it.
// Keep the draft itself available for recovery and closing safeguards.
func (a *App) setHiddenDrafts(next map[int64]bool) {
	for id := range a.hiddenDrafts {
		if v := a.drafts[id].view; !next[id] && v != nil {
			a.adjustDraftCounts(library.Counts{}, v.Delta)
		}
	}
	for id := range next {
		d, ok := a.drafts[id]
		if !ok {
			delete(next, id)
		} else if !a.hiddenDrafts[id] && d.view != nil {
			a.adjustDraftCounts(d.view.Delta, library.Counts{})
		}
	}
	a.hiddenDrafts = next
}

// Update totals in constant time per changed track. Do not touch SQLite
// or invalidate the editor and the virtual list on each keystroke.
func (a *App) replaceDraft(id int64, d draft) {
	var before, after library.Counts
	hidden := a.hiddenDrafts[id]
	if previous := a.drafts[id].view; previous != nil {
		before = previous.Delta
	}
	if !d.onDisk && d.patch.Empty() {
		delete(a.drafts, id)
		if a.dirty.Set(id, false) {
			a.draftIDs = nil
			delete(a.hiddenDrafts, id)
		}
	} else {
		a.drafts[id] = d
		if a.dirty.Set(id, true) {
			a.draftIDs = nil
		}
		if d.view != nil {
			after = d.view.Delta
		}
	}
	if !hidden && before != after {
		a.adjustDraftCounts(before, after)
		a.setCounts(a.diskCounts)
	}
}

func draftFilter(filter string) bool {
	switch filter {
	case "tags", "missingTitle", "missingArtist", "missingAlbum", "lyrics", "hasLyrics", "cover", "hasCover":
		return true
	}
	return false
}

func (a *App) usesDrafts() bool {
	return a.filter.Peek() == "dirty" || draftFilter(a.filter.Peek()) || a.search.Peek() != ""
}

func (a *App) listDrafts(q library.Query) (views []*library.DraftView, restore []int64) {
	relevant := draftFilter(q.Filter) || q.Text != ""
	for id, d := range a.drafts {
		if d.view == nil {
			if d.onDisk {
				restore = append(restore, id)
			}
		} else if relevant {
			views = append(views, d.view)
		}
	}
	return
}
