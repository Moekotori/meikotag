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

// Update totals in constant time per changed track. Do not touch SQLite
// or invalidate the editor and the virtual list on each keystroke.
func (a *App) replaceDraft(id int64, d draft) {
	var before, after library.Counts
	if previous := a.drafts[id].view; previous != nil {
		before = previous.Delta
	}
	if !d.onDisk && d.patch.Empty() {
		delete(a.drafts, id)
		a.dirty.Delete(id)
	} else {
		a.drafts[id] = d
		a.dirty.Add(id)
		if d.view != nil {
			after = d.view.Delta
		}
	}
	if before != after {
		a.draftDelta.Missing += after.Missing - before.Missing
		a.draftDelta.Lyrics += after.Lyrics - before.Lyrics
		a.draftDelta.Cover += after.Cover - before.Cover
		a.setCounts(a.diskCounts)
	}
}

func draftFilter(filter string) bool {
	return filter == "tags" || filter == "lyrics" || filter == "cover"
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
