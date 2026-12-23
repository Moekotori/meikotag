package uiapp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

// A partial approval is not proof that the requested scope is complete.
func (r *planFile) approvedProfile() string {
	for _, omitted := range r.omitted {
		if omitted {
			return ""
		}
	}
	return r.filled
}
func payloadSize(tags media.Tags) int64 {
	var n int64
	for k, vs := range tags {
		n += int64(len(k))
		for _, v := range vs {
			n += int64(len(v))
		}
	}
	return n
}
func (a *App) previewFile(ctx context.Context, t media.Summary, j job) planFile {
	row := planFile{original: media.Record{Summary: t}}
	r, skip, err := j.readFile(ctx, t)
	if err != nil {
		row.problem = err.Error()
		return row
	}
	if skip != "" {
		row.note = skip
		return row
	}
	if err = a.db.CheckCompletion(ctx, t, j.folders); err != nil {
		row.problem = err.Error()
		return row
	}
	result, err := a.propose(ctx, r, j)
	row.original = r
	row.note = result.note
	if err != nil {
		row.problem = err.Error()
		return row
	}
	if result.partial != "" {
		row.note += " · 缺少" + result.partial
	}
	row.proposal = result.patch
	row.filled = result.profile(j)
	row.selected = row.ready()
	if result.matched && result.patch.Empty() && result.partial == "" {
		row.note = "无可写差异 " + row.note
	}
	return row
}

// Keep the original selection order regardless of network completion order.
// The preview never overwrites the last resumable write queue. On cancellation
// return just the finished rows for explicit review, without applying anything.
func (a *App) onlinePlan(parent context.Context, p *reviewPlan) (*reviewPlan, error) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	j := *p.opt.batch
	j.pending = p.opt.pending
	j.folders = p.opt.folders
	workers := min(j.concurrency(), max(1, len(p.rows)))
	if workers > 1 {
		ctx = match.BatchContext(ctx)
	}
	j.reads = make(chan struct{}, 2)
	j.art = make(chan struct{}, 2)
	tasks := make(chan task, workers)
	var work sync.WaitGroup
	var done, last atomic.Int64
	var budget previewBudget
	start := time.Now()
	for range workers {
		work.Go(func() {
			local, closeDB := library.EchoSession(ctx)
			defer closeDB()
			current := j
			for entry := range tasks {
				if local.Err() != nil {
					return
				}
				current.item = entry.item
				row := a.previewFile(local, entry.track, current)
				if local.Err() != nil {
					return
				}
				if !budget.reserve(row.original.Tags, nil) || !budget.reserve(row.proposal.Tags, row.proposal.Cover) {
					cancel(errPreviewLimit)
					return
				}
				row.original.ID = entry.item.ID
				p.rows[entry.item.Seq] = row
				n := done.Add(1)
				if a.c != nil {
					elapsed, prev := int64(time.Since(start)), last.Load()
					if (prev == 0 || elapsed-prev >= int64(140*time.Millisecond)) && last.CompareAndSwap(prev, elapsed) {
						message := fmt.Sprintf("预览补全  ·  并发 %d  ·  %s / %s", workers, count(int(n)), count(len(p.rows)))
						a.c.Post(func() { a.status.Set(message) })
					}
				}
			}
		})
	}
	profile := j.profile()
	if j.force {
		profile = ""
	}
feed:
	for first := 0; first < len(p.opt.ids) && ctx.Err() == nil; first += 128 {
		ids := p.opt.ids[first:min(len(p.opt.ids), first+128)]
		page, err := a.db.Page(ctx, ids)
		if err != nil {
			cancel(err)
			break
		}
		filled, err := a.db.CompletedItems(ctx, ids, profile)
		if err != nil {
			cancel(err)
			break
		}
		for i, id := range ids {
			w := filled[id]
			w.ID, w.Seq = id, int64(first+i)
			select {
			case tasks <- task{w, page[id]}:
			case <-ctx.Done():
				break feed
			}
		}
	}
	close(tasks)
	work.Wait()
	p.previewBytes = budget.used
	if err := context.Cause(ctx); err != nil {
		if errors.Is(err, errPreviewLimit) {
			return p.splitPreview()
		}
		if !errors.Is(err, context.Canceled) || done.Load() == 0 || a.ctx.Err() != nil {
			return nil, err
		}
		out := p.rows[:0]
		for _, v := range p.rows {
			if v.original.ID != 0 {
				out = append(out, v)
			}
		}
		clear(p.rows[len(out):])
		p.rows = out
		p.remaining = nil
		if a.c != nil {
			a.c.Post(func() { a.c.Toast(fmt.Sprintf("预览已停止，保留已处理的 %d 首供核对", len(out))) })
		}
	}
	return p, nil
}
