package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type folderArtwork struct {
	picture organize.Artwork
	err     error
}

// Only the builder owns the page cache and the temporary whole-selection data.
type localPlan struct {
	*reviewPlan
	gains      *gainState
	db         *library.Store
	page       map[int64]media.Summary
	files      []media.Record
	covers     map[string]folderArtwork
	requests   []library.RenameRequest
	renameRows []int
	budget     int
}

func (a *App) makeLocalPlan(ctx context.Context, p *reviewPlan) (*reviewPlan, error) {
	ctx, closeDB := library.EchoSession(ctx)
	defer closeDB()
	o := p.opt
	b := localPlan{reviewPlan: p, db: a.db, budget: previewLimit}
	if len(o.groups) > 0 || len(o.tracks) > 0 || o.mode == numberMode || o.rules != nil {
		b.files = make([]media.Record, len(o.ids))
	}
	var last time.Time
	for i, id := range o.ids {
		if o.transfer != nil && i > 0 && b.budget < 48<<20 {
			p.rows = p.rows[:i]
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Since(last) > 160*time.Millisecond {
			last = time.Now()
			message := fmt.Sprintf("核对 %s   ·   %d / %d", modeLabel(o.mode), i+1, len(o.ids))
			a.c.Post(func() { a.status.Set(message) })
		}
		if err := b.prepareRow(ctx, i, id); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(b.requests) > 0 {
		a.c.Post(func() { a.status.Set("正在核对外置歌词和播放列表…") })
		if err := b.planRenames(ctx); err != nil {
			return nil, err
		}
	}
	b.finishSelection()
	if err := b.finishGain(); err != nil {
		return nil, err
	}
	return p, nil
}

func draftBytes(p media.Patch) int {
	n := previewTagBytes(p.Tags)
	if p.Pictures == nil {
		return n + len(p.Cover)
	}
	for _, pic := range p.Pictures {
		n += len(pic.Data)
	}
	return n
}

// A missing or changed track is a reviewable row. A failed page or draft
// read leaves the whole selection incomplete and must stop the preview.
func (b *localPlan) prepareRow(ctx context.Context, i int, id int64) error {
	row := &b.rows[i]
	if err := row.loadDraft(ctx, b.db, b.opt, id); err != nil {
		return err
	}
	if b.opt.pending[id].onDisk {
		b.budget -= draftBytes(row.before.patch)
		if b.budget < 0 {
			return errPreviewLimit
		}
	}
	const pageSize = 128
	if i%pageSize == 0 {
		ids := b.opt.ids
		page, err := b.db.Page(ctx, ids[i:min(i+pageSize, len(ids))])
		if err != nil {
			return err
		}
		b.page = page
	}
	t, ok := b.page[id]
	if !ok {
		row.problem = "已移出曲库"
		return nil
	}
	if b.files != nil {
		b.files[i].Summary = t
	}
	r, err := row.readOriginal(ctx, b.db, b.opt, t)
	if err != nil {
		row.problem = err.Error()
		return nil
	}
	b.budget -= previewTagBytes(r.Tags)
	if b.budget < 0 {
		return errPreviewLimit
	}
	local := row.local()
	if b.files != nil {
		b.files[i] = local
	}
	if err := b.propose(ctx, i, r, local); err != nil {
		return err
	}
	if b.budget < 0 {
		return errPreviewLimit
	}
	if row.caution == "" {
		row.caution = local.Tags.CreditChange(row.proposal.Tags)
	}
	row.selected = row.ready() && row.caution == ""
	return nil
}

func (b *localPlan) propose(ctx context.Context, i int, r, local media.Record) error {
	row, o := &b.rows[i], b.opt
	var err error
	switch o.mode {
	case sourceLyricsMode:
		err = o.lyricList.propose(row, i, local)
		b.budget -= previewTagBytes(row.proposal.Tags)
	case toneMode:
		err = o.tone.measureRow(ctx, row, local)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b.budget -= previewTagBytes(row.proposal.Tags)
	case gainMode:
		err = b.measureGain(ctx, row, local)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && o.gain.album {
			return fmt.Errorf("整专测量未完成 · %s · %w", r.DisplayTitle(), err)
		}
	case transferMode:
		err = o.transfer.propose(ctx, i, row, o.folders)
		b.budget -= o.transfer.retained(&row.proposal)
	case actionsMode, fingerprintMode:
		if o.textOp != nil {
			row.proposal, row.note, err = o.textOp(i, local)
		} else {
			row.proposal, row.note, err = o.rules.Apply(local.Summary, local.Tags)
		}
		b.budget -= previewTagBytes(row.proposal.Tags)
		for _, vs := range row.proposal.Tags {
			if len(vs) == 0 {
				row.caution = clearWarning
				break
			}
		}
	case artworkMode, albumCoverMode, folderMode:
		if o.gallery != nil {
			err = b.proposeGallery(ctx, row, r, local)
		} else {
			err = b.proposeCover(ctx, row, r.Cover, local)
		}
	case renameMode:
		if !row.before.patch.Empty() {
			row.problem = "请先保存或撤销此曲草稿"
			return nil
		}
		var to string
		to, err = o.pattern.Filename(r)
		if err == nil {
			b.requests = append(b.requests, library.RenameRequest{Track: b.page[r.ID], To: to})
			b.renameRows = append(b.renameRows, i)
			row.note = filepath.Base(to)
		}
	case extractMode:
		var tags media.Tags
		tags, err = o.pattern.Extract(r.Path)
		if err == nil {
			row.proposal = (match.Resolved{Candidate: match.Candidate{Tags: tags}}).ForTrack(match.OnlyTags, local, o.empty)
		}
	case pasteMode, albumMode, numberMode:
		// These modes need all local tracks before proposing any changes.
	default:
		return errors.New("缺少批量处理设置")
	}
	if err != nil {
		row.problem = err.Error()
	}
	return nil
}

func (b *localPlan) proposeCover(ctx context.Context, row *planFile, original []byte, local media.Record) error {
	o := b.opt
	if !row.before.patch.ChangeCover {
		local.Cover = original
	}
	cover := o.cover
	switch o.mode {
	case artworkMode:
		var err error
		row.proposal, row.note, err = o.artwork.propose(ctx, local, &b.budget)
		return err
	case albumCoverMode:
		if why := match.EditionOf(local.Tags).Conflict(o.edition, false); why != "" {
			return errors.New(why)
		}
	case folderMode:
		if o.empty && local.HasCover {
			row.note = "已有封面"
			return nil
		}
		dir := filepath.Dir(local.Path)
		entry, ok := b.covers[dir]
		if !ok {
			entry.picture, entry.err = organize.FolderCover(ctx, local.Path)
			if b.covers == nil {
				b.covers = make(map[string]folderArtwork)
			}
			b.covers[dir] = entry
			b.budget -= len(entry.picture.Data)
		}
		if entry.err != nil {
			return entry.err
		}
		cover, row.note = entry.picture.Data, entry.picture.Path
		if bytes.Equal(cover, original) {
			row.original.Cover = cover
		}
	}
	if o.mode == albumCoverMode && local.CoverDowngrade(cover) {
		row.note = "保留更清晰的原图，可在比对封面与附件中手动选择"
		return nil
	}
	if o.mode == folderMode && !local.SameCover(cover) {
		row.proposal = media.Patch{ChangeCover: true, Cover: cover}
		if local.CoverDowngrade(cover) {
			row.caution = "新封面分辨率较低，请核对"
		}
		return nil
	}
	row.proposal = (match.Resolved{Cover: cover}).ForTrack(match.OnlyCover, local, o.empty)
	return nil
}

func (b *localPlan) planRenames(ctx context.Context) error {
	planned, err := b.db.PlanRenames(ctx, b.requests, b.opt.playlistDir)
	if err != nil {
		return err
	}
	for j, entry := range planned {
		row := &b.rows[b.renameRows[j]]
		row.rename = entry
		if entry.Err != nil {
			row.problem = entry.Err.Error()
		}
		row.selected = row.ready() && entry.Warning == ""
	}
	return nil
}

func (p *reviewPlan) pairTracks(files []media.Record) {
	p.links = organize.Pair(files, p.opt.tracks)
	for i := range p.rows {
		p.pairRow(i)
	}
}

func (b *localPlan) finishSelection() {
	o, p, files := b.opt, b.reviewPlan, b.files
	if o.rules != nil {
		for i, warning := range o.rules.CreditWarnings(files) {
			row := &p.rows[i]
			if warning != "" && len(row.proposal.Tags["ALBUMARTIST"]) > 0 {
				row.caution = warning
				row.selected = false
			}
		}
	}
	if len(o.groups) > 0 {
		p.pairReleases(files)
	} else if len(o.tracks) > 0 {
		p.pairTracks(files)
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
}
