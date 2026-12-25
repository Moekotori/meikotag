package uiapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const releasesMode = "按目录校对发行"

type releaseBoard struct {
	groups               []releaseReview
	skipped              []string
	source, region, root string
	selected, empty      bool
	focus                int
}
type releaseReview struct {
	group   organize.ReleaseGroup
	query   string
	options []match.Album
	chosen  match.Album
	items   []match.Candidate
	diff    organize.ReleaseDifference
	failure string
	checked bool
	staged  int
}

func (v releaseReview) ready() bool { return v.failure == "" && len(v.items) > 0 }
func (v releaseReview) label() string {
	switch {
	case v.failure != "":
		return v.failure
	case v.staged > 0:
		return fmt.Sprintf("已暂存 %d 首", v.staged)
	case len(v.items) > 0:
		return fmt.Sprintf("%d 处差异 · 缺 %d · 多 %d · 重复 %d · 待核对 %d", v.diff.Changes, v.diff.Missing, v.diff.Extra, v.diff.Duplicate, v.diff.Review)
	case len(v.options) > 0:
		return fmt.Sprintf("可选发行 %d 个，请选择", len(v.options))
	default:
		return "尚未查询"
	}
}

type releaseProvider interface {
	Albums(context.Context, string, string, string) ([]match.Album, error)
	AlbumTracks(context.Context, match.Album) ([]match.Candidate, error)
}

func (v *releaseReview) lookup(ctx context.Context, c releaseProvider, source, region string, chosen match.Album, empty bool) {
	v.failure = ""
	v.staged = 0
	v.items = nil
	v.chosen = chosen
	v.checked = false
	v.diff = v.group.Inspect(nil, empty)
	if len(v.group.Files) > 2000 {
		v.failure = "单组超过 2,000 首，请缩小选区"
		return
	}
	if chosen.ID == "" {
		v.options = nil
		if strings.TrimSpace(v.query) == "" {
			v.failure = "请输入检索词"
			return
		}
		list, e := c.Albums(ctx, source, v.query, region)
		if e != nil {
			v.failure = e.Error()
			return
		}
		v.options = list
		if len(list) == 0 {
			v.failure = "未找到发行，请修改关键词重试"
		}
		return
	}
	items, e := c.AlbumTracks(ctx, chosen)
	if e != nil {
		v.failure = e.Error()
		return
	}
	if len(items) == 0 || len(items) > 2000 {
		v.failure = "曲目表为空或超过 2,000 首"
		return
	}
	tracks := make([]organize.Track, len(items))
	for i, t := range items {
		if why := chosen.Edition().Conflict(match.EditionOf(t.Tags), false); why != "" {
			v.failure = why
			return
		}
		tracks[i] = organize.Track{Tags: t.Tags, Millis: t.Millis}
	}
	v.diff = v.group.Inspect(tracks, empty)
	v.items = items
	v.checked = v.diff.Changes > 0 && v.diff.Duplicate == 0 && v.diff.Review == 0 && v.diff.Missing == 0 && v.diff.Extra == 0
}
func (v *releaseReview) bytes() int {
	size := len(v.options)*960 + len(v.items)*1024
	for _, item := range v.items {
		size += previewTagBytes(item.Tags) + len(item.Tags)*100
		for _, w := range item.Works {
			size += previewTagBytes(w) + len(w)*100
		}
	}
	for _, s := range v.diff.Details {
		size += len(s)
	}
	for _, a := range v.options {
		size += len(a.Title) + len(a.Artist) + len(a.Note) + len(a.ArtURL)
	}
	return size
}
func (b *releaseBoard) load(ctx context.Context, src fieldSource, set trackSet, c releaseProvider, progress func(string)) error {
	b.groups, b.skipped, b.focus = nil, nil, 0
	files, skip, _, e := src.readMatchFiles(ctx, set, b.root, b.root != "")
	if e != nil {
		return e
	}
	b.skipped = skip
	groups := organize.GroupReleases(files)
	b.groups = make([]releaseReview, len(groups))
	for i, g := range groups {
		b.groups[i] = releaseReview{group: g, query: strings.TrimSpace(g.Artist + " " + g.Title), chosen: g.Pinned}
	}
	budget := previewLimit / 2
	for i := range b.groups {
		if e := ctx.Err(); e != nil {
			return e
		}
		v := &b.groups[i]
		progress(fmt.Sprintf("校对 %d / %d · %s", i+1, len(groups), v.group.Title))
		if budget < 1024 {
			v.failure = "超出预览预算，请缩小选区"
			continue
		}
		v.lookup(ctx, c, b.source, b.region, v.group.Pinned, b.empty)
		if size := v.bytes(); size <= budget {
			budget -= size
		} else {
			v.dropLarge()
		}
	}
	return ctx.Err()
}
func (v *releaseReview) dropLarge() {
	v.checked = false
	v.items = nil
	v.options = nil
	v.failure = "超出预览预算，请缩小选区"
	v.diff = organize.ReleaseDifference{}
}

func (a *App) reviewReleases(w *organizer, one int) {
	b := w.board
	o := planOptions{mode: albumMode, returnTo: w, empty: b.empty}
	for i, v := range b.groups {
		if !v.ready() || (one >= 0 && one != i) || (one < 0 && !v.checked) {
			continue
		}
		if len(o.ids)+len(v.group.Files) > 2000 {
			break
		}
		o.groups = append(o.groups, i)
		for _, r := range v.group.Files {
			o.ids = append(o.ids, r.ID)
		}
	}
	if len(o.groups) == 0 {
		a.c.Toast("请先选择有曲目表的发行")
		return
	}
	if len(o.groups) == 1 {
		o.setCandidates(b.groups[o.groups[0]].items)
	}
	a.organizer.Set(nil)
	a.preparePlan(o)
}

// Pair within each group, never across selected releases. A single group
// retains the normal album remapping controls. Batch rows are read-only
// suggestions until selected and staged in the common draft history.
func (p *reviewPlan) pairReleases(files []media.Record) {
	start := 0
	for _, gi := range p.opt.groups {
		v := p.opt.returnTo.board.groups[gi]
		end := start + len(v.group.Files)
		for j, r := range v.group.Files {
			cur := files[start+j]
			if r.Path != cur.Path || r.Stamp != cur.Stamp || organize.ReleaseKey(r.Tags) != organize.ReleaseKey(cur.Tags) {
				p.rows[start+j].problem = media.ErrChanged.Error()
			}
		}
		if len(p.opt.groups) == 1 {
			p.pairTracks(files)
			return
		}
		o := planOptions{mode: albumMode, empty: p.opt.empty}
		o.setCandidates(v.items)
		sub := reviewPlan{opt: o, rows: p.rows[start:end]}
		sub.pairTracks(files[start:end])
		for i, l := range sub.links {
			r := &sub.rows[i]
			if !l.Trusted && r.caution == "" {
				r.caution = l.Reason
			}
			if len(o.works[l.Index]) > 1 {
				r.proposal = media.Patch{}
				r.caution = "请在单组预览中选择作品"
				r.selected = false
			}
			r.note = v.group.Title + " · " + r.note
		}
		start = end
	}
}
func (p *reviewPlan) markGroups(next changeset) {
	for _, i := range p.opt.groups {
		v := &p.opt.returnTo.board.groups[i]
		v.staged = 0
		for _, f := range v.group.Files {
			if _, ok := next[f.ID]; ok {
				v.staged++
			}
		}
		if v.staged > 0 {
			v.checked = false
		}
	}
}

func (b *releaseBoard) retry(ctx context.Context, c releaseProvider, index int, q string, choice match.Album) error {
	if index < 0 || index >= len(b.groups) {
		return errors.New("请先选择一组")
	}
	v := b.groups[index]
	v.query = q
	v.lookup(ctx, c, b.source, b.region, choice, b.empty)
	if err := ctx.Err(); err != nil {
		return err
	}
	budget := previewLimit / 2
	for i := range b.groups {
		if i != index {
			budget -= b.groups[i].bytes()
		}
	}
	if v.bytes() > budget {
		v.dropLarge()
	}
	b.groups[index] = v
	return nil
}
