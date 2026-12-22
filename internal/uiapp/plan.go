package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const (
	pasteMode   = "粘贴曲目表"
	albumMode   = "整专匹配"
	folderMode  = "嵌入目录封面"
	extractMode = "从文件名提取"
	renameMode  = "模板重命名"
	numberMode  = "连续编号"
	exportMode  = "导出歌词和封面"
	saveMode    = "保存草稿"
)

type planOptions struct {
	mode                  string
	ids                   []int64
	pending               changeset
	text                  string
	tracks                []organize.Track
	cover                 []byte
	pattern               *organize.Template
	byDisc, totals, empty bool
	start, disc           int
	batch                 *job
}
type planFile struct {
	original media.Record
	before   draft
	// proposal is retained separately so a skipped field can be re-enabled.
	proposal              media.Patch
	omitted               map[string]bool
	note, problem, filled string
	rename                library.RenamePlan
	selected              bool
}
type reviewPlan struct {
	editing      *ui.Signal[int]
	opt          planOptions
	rows         []planFile
	links        []organize.Link
	focus, rev   *ui.Signal[int]
	onlyProblems *ui.Signal[bool]
}

func (r *planFile) local() media.Record {
	if r.before.patch.Empty() {
		return r.original
	}
	e := editor{record: r.original, patch: r.before.patch}
	return e.track()
}
func (r *planFile) patch() media.Patch {
	p := r.proposal
	if len(r.omitted) == 0 {
		return p
	}
	p.Tags = maps.Clone(p.Tags)
	for k, skip := range r.omitted {
		if !skip {
			continue
		}
		if k == coverChange {
			p.ChangeCover = false
			p.Cover = nil
		} else {
			delete(p.Tags, k)
		}
	}
	return p
}
func (r *planFile) ready() bool {
	if r.problem != "" {
		return false
	}
	if r.rename.To != "" || r.proposal.ChangeCover && !r.omitted[coverChange] {
		return true
	}
	for k := range r.proposal.Tags {
		if !r.omitted[k] {
			return true
		}
	}
	return false
}
func (p *reviewPlan) pairRow(i int) {
	r := &p.rows[i]
	if r.problem != "" {
		p.links[i] = organize.Link{Index: -1, Reason: r.problem}
		return
	}
	link := p.links[i]
	r.note = link.Reason
	r.proposal = media.Patch{Tags: media.Tags{}}
	r.omitted = nil
	if link.Index >= 0 {
		track := p.opt.tracks[link.Index]
		resolved := match.Resolved{Candidate: match.Candidate{Tags: track.Tags}, Cover: p.opt.cover}
		r.proposal = resolved.ForTrack(match.All, r.local(), p.opt.empty)
	}
	r.selected = link.Trusted && r.ready()
}
func (a *App) previewBatch(work job) {
	mode := "批量编辑"
	if work.drafts {
		mode = saveMode
	} else if work.scope != "" {
		mode = "批量补全"
	}
	if work.targets.n > 10000 {
		a.c.Toast("预览每次最多一万首。直接写入可分批处理整个选择。")
		return
	}
	a.preparePlan(planOptions{mode: mode, ids: slices.Collect(work.targets.ids), batch: &work, empty: work.emptyOnly})
}

func (a *App) preparePlan(o planOptions) {
	if !a.canWrite() || len(o.ids) == 0 {
		return
	}
	o.pending = make(changeset)
	for _, id := range o.ids {
		if d, ok := a.drafts[id]; ok {
			o.pending[id] = d
		}
	}
	if o.batch != nil && o.batch.drafts {
		o.batch.pending = o.pending
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.status.Set("正在准备预览…")
	a.writing.Set(true)
	go func() {
		defer cancel()
		var plan *reviewPlan
		err := a.journal.flush()
		if err == nil {
			plan, err = a.makePlan(ctx, o)
		}
		if ctx.Err() != nil && plan == nil {
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.status.Set("")
			a.writing.Set(false)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					if o.mode == pasteMode {
						a.organizer.Set(&organizer{mode: o.mode, ids: o.ids, text: o.text, empty: o.empty})
					}
					a.notice(err)
				}
				return
			}
			plan.focus = ui.NewSignal(0)
			plan.rev = ui.NewSignal(0)
			plan.editing = ui.NewSignal(0)
			plan.onlyProblems = ui.NewSignal(false)
			a.plan.Set(plan)
		})
	}()
}

// Do not retain the original artwork for every song. Keep its description
// and load only proposed images, sharing one buffer per directory/album.
func (a *App) makePlan(ctx context.Context, o planOptions) (*reviewPlan, error) {
	var err error
	if o.mode == pasteMode && len(o.tracks) == 0 {
		o.tracks, err = organize.Parse(o.text)
		if err != nil {
			return nil, err
		}
	}
	if len(o.ids) > 10000 || len(o.tracks) > 0 && len(o.ids) > 2000 {
		return nil, errors.New("请分组预览，整专配对每次至多 2,000 首，其他预览至多 10,000 首")
	}
	p := &reviewPlan{opt: o, rows: make([]planFile, len(o.ids))}
	if o.batch != nil && o.batch.source == webSource && o.batch.scope != "" && !o.batch.drafts {
		return a.onlinePlan(ctx, p)
	}
	ctx, closeDB := library.EchoSession(ctx)
	defer closeDB()
	var files []media.Record
	if len(o.tracks) > 0 || o.mode == numberMode {
		files = make([]media.Record, len(o.ids))
	}
	var page map[int64]media.Summary
	art := make(map[string]organize.Artwork)
	artErrors := make(map[string]error)
	dests := map[string]int{}
	last := time.Time{}
	budget := 128 << 20
	for i, id := range o.ids {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if time.Since(last) > 160*time.Millisecond {
			last = time.Now()
			message := fmt.Sprintf("核对 %s   ·   %d / %d", o.mode, i+1, len(o.ids))
			a.c.Post(func() { a.status.Set(message) })
		}
		row := &p.rows[i]
		row.before = o.pending[id]
		if row.before.onDisk {
			if row.before, err = a.readDraft(ctx, id); err != nil {
				return nil, err
			}
			budget -= len(row.before.patch.Cover) + int(payloadSize(row.before.patch.Tags))
			if budget < 0 {
				return nil, errors.New("本次预览内容超过 128 MiB，请分批处理")
			}
		}
		row.original.ID = id
		if i%128 == 0 {
			page, err = a.db.Page(ctx, o.ids[i:min(i+128, len(o.ids))])
			if err != nil {
				return nil, err
			}
		}
		t, ok := page[id]
		if !ok {
			row.problem = "已移出曲库"
			continue
		}
		row.original.Summary = t
		if files != nil {
			files[i].Summary = t
		}
		r, e := media.Read(t.Path)
		if e != nil {
			row.problem = e.Error()
			continue
		}
		r.ID = id
		if t.Modified >= 0 && t.Stamp != r.Stamp || !row.before.patch.Empty() && (row.before.stamp != r.Stamp || row.before.revision != "" && row.before.revision != r.Revision) {
			row.problem = media.ErrChanged.Error()
			continue
		}
		if o.mode != renameMode {
			if err := a.db.CheckEcho(ctx, id, t.Path); err != nil {
				row.problem = err.Error()
				continue
			}
		}
		for k, vs := range r.Tags {
			budget -= len(k)
			for _, v := range vs {
				budget -= len(v)
			}
		}
		if budget < 0 {
			return nil, errors.New("本次预览内容超过 128 MiB，请分批处理")
		}
		row.original = r
		row.original.CompactArtwork()
		local := row.local()
		if files != nil {
			files[i] = local
		}
		if o.mode == saveMode {
			local = r
		}
		switch o.mode {
		case renameMode:
			if !row.before.patch.Empty() {
				row.problem = "请先保存或撤销此曲草稿"
				continue
			}
			var to string
			to, e = o.pattern.Filename(r)
			if e == nil {
				row.rename, e = a.db.PlanRename(ctx, t, to)
				row.note = filepath.Base(to)
				if e == nil {
					key := strings.ToLower(to)
					if j, exists := dests[key]; exists {
						p.rows[j].problem = "多个文件将使用相同名称"
						p.rows[j].selected = false
						row.problem = p.rows[j].problem
					} else {
						dests[key] = i
					}
				}
			}
		case "专辑封面":
			if !row.before.patch.ChangeCover {
				local.Cover = r.Cover
			}
			row.proposal = (match.Resolved{Cover: o.cover}).ForTrack(match.OnlyCover, local, o.empty)
		case folderMode:
			if o.empty && local.HasCover {
				row.note = "已有内嵌封面"
				continue
			}
			dir := filepath.Dir(t.Path)
			pic, ok := art[dir]
			if !ok {
				pic, e = organize.FolderCover(ctx, t.Path)
				art[dir], artErrors[dir] = pic, e
				budget -= len(pic.Data)
			} else {
				e = artErrors[dir]
			}
			if e == nil {
				row.note = pic.Path
				if bytes.Equal(pic.Data, r.Cover) {
					row.original.Cover = pic.Data
				}
				if !row.before.patch.ChangeCover {
					local.Cover = r.Cover
				}
				row.proposal = (match.Resolved{Cover: pic.Data}).ForTrack(match.OnlyCover, local, o.empty)
			}
		case extractMode:
			var tags media.Tags
			tags, e = o.pattern.Extract(r.Path)
			if e == nil {
				row.proposal = (match.Resolved{Candidate: match.Candidate{Tags: tags}}).ForTrack(match.OnlyTags, local, o.empty)
			}
		case pasteMode, albumMode, numberMode:
			continue
		default:
			if o.batch == nil {
				return nil, errors.New("缺少批量处理设置")
			}
			if !row.before.patch.ChangeCover {
				local.Cover = r.Cover
			}
			if !o.batch.drafts && !row.before.patch.Empty() {
				row.note = "已有草稿，已跳过"
				continue
			}
			if o.batch.drafts {
				row.proposal = row.before.patch
			} else {
				row.proposal, row.note, e = a.batchPatch(ctx, local, *o.batch)
				budget -= len(row.proposal.Cover)
				for _, vs := range row.proposal.Tags {
					for _, v := range vs {
						budget -= len(v)
					}
				}
			}
		}
		if budget < 0 {
			return nil, errors.New("预览内容超过 128 MiB，请分批处理")
		}
		if e != nil {
			row.problem = e.Error()
		}
		row.selected = row.ready()
	}
	if len(o.tracks) > 0 {
		p.links = organize.Pair(files, o.tracks)
		for i := range p.rows {
			p.pairRow(i)
		}
	}
	if o.mode == numberMode {
		tags := organize.Number(files, o.start, o.disc, o.byDisc, o.totals)
		for i, r := range files {
			row := &p.rows[i]
			if row.problem != "" {
				continue
			}
			row.proposal = (match.Resolved{Candidate: match.Candidate{Tags: tags[i]}}).ForTrack(match.OnlyTags, r, false)
			row.selected = row.ready()
		}
	}
	return p, nil
}

func (a *App) acceptPlan(p *reviewPlan) {
	if a.plan.Peek() != p || !a.canWrite() {
		return
	}
	work := job{backup: a.backup.Peek(), pending: changeset{}, renames: map[int64]library.RenamePlan{}}
	next := changeset{}
	var selected []int64
	for i := range p.rows {
		row := &p.rows[i]
		if !row.selected || !row.ready() {
			continue
		}
		r := row.original
		if !sameDraft(a.drafts[r.ID], p.opt.pending[r.ID]) {
			a.c.Toast("已有草稿发生变化，请重新预览")
			return
		}
		selected = append(selected, r.ID)
		switch p.opt.mode {
		case renameMode:
			work.renames[r.ID] = row.rename
		case saveMode:
			work.pending[r.ID] = row.before
		default:
			d := patchOn(r, row.before.patch, row.patch())
			if err := d.patch.Validate(); err != nil {
				a.notice(fmt.Errorf("%s · %w", r.DisplayTitle(), err))
				return
			}
			d.filled = row.approvedProfile()
			next[r.ID] = d
		}
	}
	work.targets = sliceSet(selected)
	if len(selected) == 0 {
		a.c.Toast("未选择有差异的文件")
		return
	}
	a.plan.Set(nil)
	switch p.opt.mode {
	case renameMode:
		a.runJob(work)
	case saveMode:
		work.renames = nil
		work.drafts = true
		a.runJob(work)
	default:
		// History must capture the full pre-edit patch, not a lazy list header.
		for i := range p.rows {
			row := &p.rows[i]
			id := row.original.ID
			if _, ok := next[id]; ok && a.drafts[id].onDisk {
				a.drafts[id] = row.before
			}
		}
		a.publish(next, "")
		a.refreshDrafts(next)
		a.c.Toast(fmt.Sprintf("已暂存 %d 首歌曲，Ctrl+Z 可撤销", len(next)))
	}
}
