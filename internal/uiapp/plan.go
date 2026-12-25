package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const (
	pasteMode   = "粘贴曲目表"
	albumMode   = "整专匹配"
	folderMode  = "导入目录封面"
	extractMode = "从文件名提取"
	renameMode  = "模板重命名"
	numberMode  = "连续编号"
	exportMode  = "导出歌词和封面"
	saveMode    = "保存草稿"
)

type planOptions struct {
	lyricList             *lyricsSelection
	groups                []int
	tone                  *toneRequest
	gain                  *gainRequest
	gallery               media.PictureList
	textOp                func(int, media.Record) (media.Patch, string, error)
	returnTo              *organizer
	edition               match.EditionIDs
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
	works                 map[int][]media.Tags
	workChoice            map[int]int
	cover                 []byte
	pattern               *organize.Template
	byDisc, totals, empty bool
	start, disc           int
	batch                 *job
}
type planFile struct {
	gainTargets map[string]string
	tone        *toneResult
	caution     string
	coverInfo   string
	original    media.Record
	before      draft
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
			p.PictureBase = ""
		} else {
			delete(p.Tags, k)
		}
	}
	for old, target := range r.gainTargets {
		if r.omitted[target] {
			delete(p.Tags, old)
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
		if target := r.gainTargets[k]; !r.omitted[k] && (target == "" || !r.omitted[target]) {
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
	r.caution = ""
	if link.Index >= 0 {
		track := p.opt.tracks[link.Index]
		resolved := match.Resolved{Candidate: match.Candidate{Tags: track.Tags}, Cover: p.opt.cover}
		local := r.local()
		if why := match.EditionOf(local.Tags).Conflict(match.EditionOf(track.Tags), false); why != "" && p.opt.mode == albumMode {
			r.caution = why
			r.note = why + "，请先核对已有标识"
			r.selected = false
			p.links[i].Trusted = false
			return
		}
		if v := p.opt.works[link.Index]; len(v) > 1 {
			resolved.Candidate.Tags = workFields(track.Tags, v, p.opt.workChoice[link.Index])
			if p.opt.workChoice[link.Index] == 0 {
				r.caution = "录音包含多部作品，选择对应乐章或仅保留作品列表"
			}
		}
		r.proposal = resolved.ForTrack(match.All, local, p.opt.empty)
		if why := local.Tags.CreditChange(r.proposal.Tags); why != "" && r.caution == "" {
			r.caution = why
		}
	}
	r.selected = link.Trusted && r.ready() && r.caution == ""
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
		if ctx.Err() != nil && (plan == nil || o.transfer != nil || o.gain != nil) {
			err = ctx.Err()
		}
		// Open on a concrete change if the first song was skipped. Do
		// this once, keeping the focus when returning from a manual match.
		focus := 0
		if err == nil && o.batch != nil {
			for i := range plan.rows {
				if plan.rows[i].selected && plan.rows[i].ready() {
					focus = i
					break
				}
			}
		}
		a.c.Post(func() {
			a.jobCancel = nil
			a.status.Set("")
			a.writing.Set(false)
			if err != nil {
				if o.collection != nil && a.ctx.Err() == nil {
					a.showCollection(o.collection)
				} else if o.returnTo != nil && a.ctx.Err() == nil {
					a.organizer.Set(o.returnTo)
				} else if o.backTo != nil && a.ctx.Err() == nil {
					a.work.dialog.Set(o.backTo)
				} else if o.batch != nil && o.batch.form != nil && a.ctx.Err() == nil {
					a.batch.Set(&o.batch.batchPanel)
				}
				if !errors.Is(err, context.Canceled) {
					a.notice(err)
				}
				return
			}
			plan.focus = ui.NewSignal(focus)
			plan.rev = ui.NewSignal(0)
			plan.editing = ui.NewSignal(0)
			plan.onlyProblems = ui.NewSignal(false)
			a.plan.Set(plan)
		})
	}()
}

func (a *App) makePlan(ctx context.Context, o planOptions) (*reviewPlan, error) {
	var err error
	if o.lyricList != nil || o.tone != nil || o.transfer != nil || o.batch != nil && o.batch.completes() || o.mode == albumMode || o.textOp != nil || o.gain != nil || o.mode == albumCoverMode || o.mode == folderMode {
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
	return a.makeLocalPlan(ctx, p)
}

func (row *planFile) loadDraft(ctx context.Context, db *library.Store, o planOptions, id int64) error {
	row.original.ID = id
	row.before = o.pending[id]
	if !row.before.onDisk {
		return nil
	}
	d, err := readDraft(ctx, db, id)
	if err != nil {
		return err
	}
	row.before = d
	return nil
}

// Keep artwork in the returned record only until the proposal is built.
// A row can retain the shared image when it matches the original bytes.
func (row *planFile) readOriginal(ctx context.Context, db *library.Store, o planOptions, t media.Summary) (media.Record, error) {
	row.original.Summary = t
	if o.folders != nil {
		if err := db.CheckCompletion(ctx, t, o.folders); err != nil {
			return media.Record{}, err
		}
	}
	r, err := media.Read(t.Path)
	if err != nil {
		return media.Record{}, err
	}
	r.ID = t.ID
	if t.Modified >= 0 && t.Stamp != r.Stamp || !row.before.patch.Empty() && (row.before.stamp != r.Stamp || row.before.revision != "" && row.before.revision != r.Revision) {
		return media.Record{}, media.ErrChanged
	}
	if o.mode != renameMode && o.folders == nil {
		if err := db.CheckEcho(ctx, t.ID, t.Path); err != nil {
			return media.Record{}, err
		}
	}
	row.original = r
	if len(r.Cover) > 0 && (o.transfer != nil || o.gallery != nil || o.mode == artworkMode || o.mode == folderMode || len(o.cover) > 0 || o.batch != nil && (o.batch.drafts || o.batch.scope != "")) {
		row.coverInfo = coverDescription(r.Cover, r.HasCover)
	}
	row.original.CompactArtwork()
	if len(o.cover) > 0 && bytes.Equal(o.cover, r.Cover) {
		row.original.Cover = o.cover
	}
	return r, nil
}

func (a *App) acceptPlan(p *reviewPlan) {
	a.commitPlan(p, false)
}

// A preview save commits the approved per-file patches. Re-running the
// original batch would lose field exclusions and manual match choices.
func (a *App) commitPlan(p *reviewPlan, saveBatch bool) {
	if a.plan.Peek() != p || !a.canWrite() {
		return
	}
	if saveBatch && (p.opt.batch == nil || p.opt.batch.drafts) {
		return
	}
	if w := p.opt.returnTo; w != nil && w.grid != nil && (w.grid.order != a.querySeq || a.querying.Peek()) {
		a.c.Toast("列表顺序已变化，请重新粘贴")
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
		if !sameDraft(a.drafts[r.ID], p.opt.pending[r.ID]) || saveBatch && !row.before.patch.Empty() {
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
			if saveBatch && d.patch.Empty() {
				a.c.Toast("差异已变化，请重新预览")
				return
			}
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
		if saveBatch {
			// Flush these exact drafts before starting the queue. A failed
			// or cancelled write leaves its draft and undo step intact.
			work.drafts, work.pending = true, next
			work.guardCompletion = p.opt.batch.completes()
			a.runJobThen(work, p.nextBatch())
			return
		}
		a.refreshDrafts(next)
		a.c.Toast(fmt.Sprintf(keyText("%d 首已存为草稿  ·  Ctrl+Z 撤销"), len(next)))
		if p.more() != 0 {
			a.nextReviewPage(p)
		} else if p.opt.lyricList != nil {
			for id := range next {
				p.opt.lyricList.list.staged[id] = true
			}
			a.organizer.Set(p.opt.returnTo)
		} else if len(p.opt.groups) > 0 {
			p.markGroups(next)
			a.organizer.Set(p.opt.returnTo)
		} else if p.opt.collection != nil {
			a.showCollection(p.opt.collection)
		}
	}
}
