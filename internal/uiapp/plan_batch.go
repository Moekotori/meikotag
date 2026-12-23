package uiapp

import (
	"bytes"
	"context"
	"errors"
	"sync"

	"meikotag/internal/media"
)

const previewLimit = 128 << 20

var errPreviewLimit = errors.New("预览内容超过 128 MiB，请分批处理")

type previewBudget struct {
	mu     sync.Mutex
	used   int
	images map[*byte]bool
}

func (b *previewBudget) reserve(tags media.Tags, cover []byte) bool {
	size := previewTagBytes(tags)
	b.mu.Lock()
	defer b.mu.Unlock()
	// Tracks from one album may share the same immutable downloaded bytes.
	if len(cover) > 0 && !b.images[&cover[0]] {
		if b.images == nil {
			b.images = make(map[*byte]bool)
		}
		b.images[&cover[0]] = true
		size += len(cover)
	}
	b.used += size
	return b.used <= previewLimit
}

func previewTagBytes(tags media.Tags) int {
	n := 0
	for k, vs := range tags {
		n += len(k)
		for _, v := range vs {
			n += len(v)
		}
	}
	return n
}

// The full record, including any embedded cover, lives only until this
// track's proposal is built. The retained row normally has no image data.
func (a *App) readPlanFile(ctx context.Context, o planOptions, id int64, row *planFile) (media.Summary, media.Record, error) {
	row.before = o.pending[id]
	row.original.ID = id
	if row.before.onDisk {
		d, e := a.readDraft(ctx, id)
		if e != nil {
			return media.Summary{}, media.Record{}, e
		}
		row.before = d
	}
	t, err := a.db.Track(id)
	if err != nil {
		return t, media.Record{}, err
	}
	row.original.Summary = t
	if o.folders != nil {
		if err := a.db.CheckCompletion(ctx, t, o.folders); err != nil {
			return t, media.Record{}, err
		}
	}
	r, err := media.Read(t.Path)
	if err != nil {
		return t, media.Record{}, err
	}
	r.ID = id
	if t.Modified >= 0 && t.Stamp != r.Stamp || !row.before.patch.Empty() && (row.before.stamp != r.Stamp || row.before.revision != "" && row.before.revision != r.Revision) {
		return t, media.Record{}, media.ErrChanged
	}
	if o.mode != renameMode && o.folders == nil {
		if err := a.db.CheckEcho(ctx, id, t.Path); err != nil {
			return t, media.Record{}, err
		}
	}
	row.original = r
	if len(r.Cover) > 0 && (o.mode == artworkMode || o.mode == folderMode || len(o.cover) > 0 || o.batch != nil && (o.batch.drafts || o.batch.scope != "")) {
		row.coverInfo = coverDescription(r.Cover, r.HasCover)
	}
	row.original.CompactArtwork()
	if len(o.cover) > 0 && bytes.Equal(o.cover, r.Cover) {
		row.original.Cover = o.cover
	}
	return t, r, nil
}

func (a *App) makeBatchPlan(parent context.Context, p *reviewPlan) (*reviewPlan, error) {
	o := p.opt
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var budget previewBudget
	phase := "核对" + o.mode
	if o.batch.networkMatch() {
		phase = "联网匹配"
	}
	progress := a.trackProgress(ctx, phase, len(o.ids), false)
	prepare := func(ctx context.Context, i int) (row planFile) {
		defer progress(false)
		_, r, err := a.readPlanFile(ctx, o, o.ids[i], &row)
		if err != nil {
			if ctx.Err() != nil {
				return planFile{}
			}
			row.problem = err.Error()
			return row
		}
		// Charge rows before they enter the ordered result window. A slow
		// request must not allow later proposals to bypass the memory limit.
		for _, pic := range row.before.patch.Pictures {
			if !budget.reserve(nil, pic.Data) {
				cancel()
				return planFile{}
			}
		}
		if !budget.reserve(r.Tags, nil) || !budget.reserve(row.before.patch.Tags, row.before.patch.Cover) {
			cancel()
			return planFile{}
		}
		if !o.batch.drafts && !row.before.patch.Empty() {
			row.note = "已有草稿，已跳过"
			return row
		}
		if o.batch.drafts {
			row.proposal = row.before.patch
		} else {
			row.proposal, row.note, err = a.batchPatch(ctx, r, *o.batch)
		}
		if !o.batch.drafts && !budget.reserve(row.proposal.Tags, row.proposal.Cover) {
			cancel()
			return planFile{}
		}
		if err != nil {
			row.problem = err.Error()
		}
		row.selected = row.ready() && row.caution == ""
		return row
	}
	runTracks(ctx, len(o.ids), o.batch.concurrency(), prepare, func(i int, row planFile) bool {
		p.rows[i] = row
		return true
	})
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if budget.used > previewLimit {
		return p.splitPreview()
	}
	return p, nil
}
