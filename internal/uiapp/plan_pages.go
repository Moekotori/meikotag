package uiapp

import (
	"reflect"

	"meikotag/internal/media"
)

// Limit the row array separately from retained tag and artwork payloads.
// Independent edits can continue on another page. Numbering, album credits,
// linked renames and other whole-selection operations must see every row.
func newReviewPage(o planOptions) (*reviewPlan, error) {
	rowBytes := int(reflect.TypeFor[planFile]().Size())
	var rest []int64
	if o.batch != nil && !o.batch.drafts {
		n := min(len(o.ids), (previewLimit/4)/rowBytes)
		o.ids, rest = o.ids[:n], o.ids[n:]
	} else {
		if len(o.groups) > 0 || len(o.tracks) > 0 || o.mode == numberMode || o.rules != nil {
			rowBytes += int(reflect.TypeFor[media.Record]().Size())
		}
		if len(o.ids) > previewLimit/rowBytes {
			return nil, errPreviewLimit
		}
	}
	return &reviewPlan{opt: o, rows: make([]planFile, len(o.ids)), remaining: rest}, nil
}

// Called after all workers stop. A slow request can leave a hole anywhere
// in the page. Only completed rows can be reviewed or staged.
func (p *reviewPlan) splitPreview() (*reviewPlan, error) {
	if p.opt.batch == nil || p.opt.batch.drafts {
		return nil, errPreviewLimit
	}
	ready := p.rows[:0]
	var pending []int64
	for i := range p.rows {
		if p.rows[i].original.ID == 0 {
			pending = append(pending, p.opt.ids[i])
		} else {
			ready = append(ready, p.rows[i])
		}
	}
	if len(ready) == 0 {
		return nil, errPreviewLimit
	}
	clear(p.rows[len(ready):])
	p.rows = ready
	// The failed reservation belongs to the next page. Count only retained
	// data so a small manual choice can still fit in this page's budget.
	var kept previewBudget
	for i := range ready {
		row := &ready[i]
		kept.reserve(row.original.Tags, nil)
		kept.reserve(row.proposal.Tags, row.proposal.Cover)
	}
	p.previewBytes = kept.used
	p.remaining = append(pending, p.remaining...)
	return p, nil
}

func (a *App) nextReviewPage(p *reviewPlan) {
	if b := p.opt.transfer; b != nil {
		a.plan.Set(nil)
		a.previewTransfers(p.opt.collection, b.rows[len(p.rows):], b.reverse)
		return
	}
	a.plan.Set(nil)
	if next := p.nextBatch(); next != nil {
		a.preparePlan(*next)
	}
}

// Retain only the unreviewed IDs, not the previous page's artwork.
func (p *reviewPlan) nextBatch() *planOptions {
	if len(p.remaining) == 0 || p.opt.batch == nil {
		return nil
	}
	work := *p.opt.batch
	work.targets = sliceSet(p.remaining)
	return &planOptions{mode: p.opt.mode, ids: p.remaining, batch: &work, empty: p.opt.empty}
}
