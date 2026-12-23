package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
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
	transfer              *transferBatch
	collection            *collectionView
	folders               *media.RhythmFolders
	rules                 *organize.Program
	backTo                *sheetRequest
	artwork               *artworkJob
	mode                  string
	ids                   []int64
	pending               changeset
	text                  string
	playlistDir           string
	tracks                []organize.Track
	cover                 []byte
	pattern               *organize.Template
	byDisc, totals, empty bool
	start, disc           int
	batch                 *job
}
type planFile struct {
	caution   string
	coverInfo string
	original  media.Record
	before    draft
	// proposal is retained separately so a skipped field can be re-enabled.
	proposal              media.Patch
	omitted               map[string]bool
	note, problem, filled string
	rename                library.RenamePlan
	selected              bool
}
type reviewPlan struct {
	previewBytes int
	reviewLeft   *ui.Signal[int]
	editing      *ui.Signal[int]
	opt          planOptions
	rows         []planFile
	remaining    []int64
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
			p.Pictures = nil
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
	a.preparePlan(planOptions{mode: mode, ids: slices.AppendSeq(make([]int64, 0, work.targets.n), work.targets.ids), batch: &work, empty: work.emptyOnly})
}

func (a *App) preparePlan(o planOptions) {
	if !a.canWrite() || len(o.ids) == 0 {
		return
	}
	o.pending = make(changeset)
	if len(a.drafts) > 0 {
		for _, id := range o.ids {
			if d, ok := a.drafts[id]; ok {
				o.pending[id] = d
			}
		}
	}
	if o.batch != nil && o.batch.drafts {
		o.batch.pending = o.pending
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = func() {
		cancel()
		a.status.Set("正在停止预览…")
	}
	if o.batch != nil && o.batch.networkMatch() {
		a.status.Set("联网匹配 0 / " + count(len(o.ids)))
	} else {
		a.status.Set("正在准备预览…")
	}
	a.writing.Set(true)
	go func() {
		defer cancel()
		var plan *reviewPlan
		err := a.journal.flush()
		if err == nil {
			plan, err = a.makePlan(ctx, o)
		}
		if ctx.Err() != nil && (plan == nil || o.transfer != nil) {
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.jobCancel = nil
			a.status.Set("")
			a.writing.Set(false)
			if err != nil {
				if o.collection != nil && a.ctx.Err() == nil {
					a.showCollection(o.collection)
				} else if o.backTo != nil && a.ctx.Err() == nil {
					a.work.dialog.Set(o.backTo)
				} else if o.batch != nil && o.batch.form != nil && a.ctx.Err() == nil {
					a.batch.Set(&o.batch.batchPanel)
				}
				if !errors.Is(err, context.Canceled) {
					if o.mode == pasteMode || o.mode == renameMode {
						a.organizer.Set(&organizer{mode: o.mode, ids: o.ids, text: o.text, empty: o.empty, playlistDir: o.playlistDir})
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
	if o.transfer != nil || o.batch != nil && o.batch.completes() || o.mode == albumMode || o.mode == "专辑封面" || o.mode == folderMode {
		o.folders = &media.RhythmFolders{}
	}
	if o.mode == pasteMode && len(o.tracks) == 0 {
		o.tracks, err = organize.Parse(o.text)
		if err != nil {
			return nil, err
		}
	}
	if len(o.tracks) > 0 && len(o.ids) > 2000 {
		return nil, errors.New("整专配对每次至多 2,000 首")
	}
	p, err := newReviewPage(o)
	if err != nil {
		return nil, err
	}
	if o.batch != nil && o.batch.source == webSource && o.batch.scope != "" && !o.batch.drafts {
		return a.onlinePlan(ctx, p)
	}
	if o.batch != nil {
		return a.makeBatchPlan(ctx, p)
	}
	ctx, closeDB := library.EchoSession(ctx)
	defer closeDB()
	var files []media.Record
	if len(o.tracks) > 0 || o.mode == numberMode || o.rules != nil {
		files = make([]media.Record, len(o.ids))
	}
	var page map[int64]media.Summary
	art := make(map[string]organize.Artwork)
	artErrors := make(map[string]error)
	var requests []library.RenameRequest
	var renameRows []int
	last := time.Time{}
	budget := previewLimit
	for i, id := range o.ids {
		if o.transfer != nil && i > 0 && budget < 48<<20 {
			p.rows = p.rows[:i]
			break
		}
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
			budget -= int(payloadSize(row.before.patch.Tags))
			if row.before.patch.Pictures == nil {
				budget -= len(row.before.patch.Cover)
			}
			for _, pic := range row.before.patch.Pictures {
				budget -= len(pic.Data)
			}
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
		if o.folders != nil {
			if err := a.db.CheckCompletion(ctx, t, o.folders); err != nil {
				row.problem = err.Error()
				continue
			}
		} else if o.mode != renameMode {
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
		if len(r.Cover) > 0 && (o.transfer != nil || o.mode == artworkMode || o.mode == folderMode || len(o.cover) > 0) {
			row.coverInfo = coverDescription(r.Cover, r.HasCover)
		}
		row.original.CompactArtwork()
		if len(o.cover) > 0 && bytes.Equal(o.cover, r.Cover) {
			row.original.Cover = o.cover
		}
		local := row.local()
		if files != nil {
			files[i] = local
		}
		if o.mode == saveMode {
			local = r
		}
		switch o.mode {
		case transferMode:
			e = o.transfer.propose(ctx, i, row, o.folders)
			budget -= o.transfer.retained(&row.proposal)
		case actionsMode:
			row.proposal, row.note, e = o.rules.Apply(local.Summary, local.Tags)
			for k, vs := range row.proposal.Tags {
				if len(vs) == 0 {
					row.caution = clearWarning
				}
				budget -= len(k)
				for _, v := range vs {
					budget -= len(v)
				}
			}
		case artworkMode:
			if !row.before.patch.ChangeCover {
				local.Cover = r.Cover
			}
			row.proposal, row.note, e = o.artwork.propose(ctx, local, &budget)
		case renameMode:
			if !row.before.patch.Empty() {
				row.problem = "请先保存或撤销此曲草稿"
				continue
			}
			var to string
			to, e = o.pattern.Filename(r)
			if e == nil {
				requests = append(requests, library.RenameRequest{Track: t, To: to})
				renameRows = append(renameRows, i)
				row.note = filepath.Base(to)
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
			return nil, errors.New("缺少批量处理设置")
		}
		if budget < 0 {
			return nil, errPreviewLimit
		}
		if e != nil {
			row.problem = e.Error()
		}
		row.selected = row.ready() && row.caution == ""
	}
	if o.rules != nil {
		for i, warning := range o.rules.CreditWarnings(files) {
			row := &p.rows[i]
			if warning != "" && len(row.proposal.Tags["ALBUMARTIST"]) > 0 {
				row.caution = warning
				row.selected = false
			}
		}
	}
	if len(requests) > 0 {
		a.c.Post(func() { a.status.Set("正在核对外置歌词和播放列表…") })
		planned, err := a.db.PlanRenames(ctx, requests, o.playlistDir)
		if err != nil {
			return nil, err
		}
		for j, entry := range planned {
			row := &p.rows[renameRows[j]]
			row.rename = entry
			if entry.Err != nil {
				row.problem = entry.Err.Error()
			}
			row.selected = row.ready() && entry.Warning == ""
		}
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
	work := job{backup: a.backup.Peek(), pending: changeset{}}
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
			work.linked = append(work.linked, row.rename)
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
		work.drafts = true
		a.runJob(work)
	default:
		// History must capture the full pre-edit patch, not a lazy list header.
		for i := range p.rows {
			row := &p.rows[i]
			id := row.original.ID
			if _, ok := next[id]; ok && a.drafts[id].onDisk {
				row.before.view = a.drafts[id].view
				a.drafts[id] = row.before
			}
		}
		a.publish(next, "")
		a.refreshDrafts(next)
		a.c.Toast(fmt.Sprintf("已暂存 %d 首歌曲，Ctrl+Z 可撤销", len(next)))
		if p.more() != 0 {
			a.nextReviewPage(p)
		} else if p.opt.collection != nil {
			a.showCollection(p.opt.collection)
		}
	}
}
