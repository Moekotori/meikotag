package uiapp

import (
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

// The queue already persists notes for skipped items. Mark only match
// decisions, never ordinary skips, as eligible for explicit review.
const reviewPrefix = library.MatchReviewPrefix

func (p *reviewPlan) initMatchReview() bool {
	n := 0
	for i := range p.rows {
		if strings.HasPrefix(p.rows[i].note, reviewPrefix) {
			n++
		}
	}
	if n == 0 {
		return false
	}
	p.reviewLeft = ui.NewSignal(n)
	return true
}

func (p *reviewPlan) matchTabs(which *ui.Signal[int]) {
	ui.DynamicOn(p.reviewLeft.Get, func(left int) {
		for _, tab := range []struct {
			key  int
			name string
		}{
			{0, "全部"}, {2, "待核对"}, {3, "待手选 " + count(left)},
		} {
			action("", tab.name, ghost, func() { which.Set(tab.key) }).Style(smallStyle, s.Padding(0, 8),
				s.When(func() bool { return which.Get() == tab.key }, s.TextColor(blue), s.Background(tint))).Disabled(tab.key == 3 && left == 0)
		}
	})
}

func reviewReason(result match.Result, reason string) string {
	if len(result.List) == 0 {
		return reason
	}
	return reviewPrefix + reason
}

type manualMatch struct {
	plan    *reviewPlan
	row     int
	report  *jobReport
	id      int64
	scope   string
	options match.Options
	empty   *ui.Signal[bool]
}

func (a *App) reviewActive(m *manualMatch) bool {
	if m.plan != nil {
		return a.plan.Peek() == m.plan && m.row >= 0 && m.row < len(m.plan.rows) && m.plan.rows[m.row].original.ID == m.id
	}
	return m.report != nil && a.report.Peek() == m.report
}

func (a *App) reviewPlanMatch(plan *reviewPlan, i int) {
	row, work := &plan.rows[i], plan.opt.batch
	if work == nil || work.source != webSource || !strings.HasPrefix(row.note, reviewPrefix) {
		return
	}
	a.openManualMatch(&manualMatch{plan: plan, row: i, id: row.original.ID, scope: work.scope, options: work.options, empty: ui.NewSignal(work.emptyOnly)}, work.skipInstrumental)
}

func (a *App) reviewReportMatch(report *jobReport, id int64) {
	var opt jobOptions
	if json.Unmarshal([]byte(report.Options), &opt) != nil || opt.Source != webSource || opt.Scope == "" {
		a.openResult(id)
		return
	}
	a.openManualMatch(&manualMatch{report: report, id: id, scope: opt.Scope, options: opt.Search, empty: ui.NewSignal(opt.Empty)}, opt.SkipInstrumental)
}

// The matching dialog sits over the original page. Never replace the active
// editor, its navigation or another track's draft to review a skipped row.
func (a *App) openManualMatch(m *manualMatch, skipInstrumental bool) {
	if !a.reviewActive(m) || !a.canWrite() || a.popMatch.Peek() != nil || m.id == 0 {
		return
	}
	if _, ok := a.drafts[m.id]; ok {
		a.c.Toast("这首歌已有草稿，请先核对草稿")
		return
	}
	hideEcho := a.hideEcho.Peek()
	a.reviewSeq++
	seq := a.reviewSeq
	go func() {
		t, err := a.db.Track(m.id)
		var record media.Record
		var skip string
		var cover *ui.Bitmap
		if err == nil {
			record, skip, err = (job{}).readTrack(a.ctx, t)
			if err == nil && skip == "" && (m.scope == match.All || m.scope == match.OnlyCover || m.scope == match.TagsAndCover) {
				cover = decodeFor(a.ctx, record.Cover, 112)
			}
			record.CompactArtwork()
		}
		var fallback media.Tags
		if err == nil && skip == "" && !hideEcho && (record.Title == "" || record.Artist == "") {
			if info := a.db.EchoDetails(a.ctx, m.id); len(info) > 0 && info[0].Warning == "" {
				fallback = info[0].Tags
			}
		}
		a.c.Post(func() {
			if a.ctx.Err() != nil || seq != a.reviewSeq || !a.reviewActive(m) || a.popMatch.Peek() != nil || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			if skip != "" {
				a.c.Toast(skip)
				return
			}
			if m.plan != nil {
				prev := m.plan.rows[m.row].original
				if prev.Path != record.Path || prev.Stamp != record.Stamp || prev.Revision != record.Revision {
					a.notice(media.ErrChanged)
					return
				}
			}
			if skipInstrumental && m.scope == match.All && match.Instrumental(record.DisplayTitle()) {
				m.scope = match.TagsAndCover
				m.options.Routes.Lyrics = ""
			}
			e := &editor{record: record, cover: ui.NewSignal(cover)}
			p := newMatchPanel(e, nil, record, m.scope, matchQuery(record, fallback))
			p.review = m
			a.popMatch.Set(p)
			a.searchOnline(p)
		})
	}()
}

func (a *App) acceptManualMatch(p *matchPanel, values media.Patch) {
	m := p.review
	if !a.reviewActive(m) || a.popMatch.Peek() != p || p.track().ID != m.id {
		return
	}
	if _, ok := a.drafts[m.id]; ok {
		a.c.Toast("草稿已变化，请先核对")
		return
	}
	if plan := m.plan; plan != nil {
		row := &plan.rows[m.row]
		if !strings.HasPrefix(row.note, reviewPrefix) || !row.proposal.Empty() {
			return
		}
		size := previewTagBytes(values.Tags) + len(values.Cover)
		if size > previewLimit-plan.previewBytes {
			a.notice(errPreviewLimit)
			return
		}
		plan.previewBytes += size
		row.proposal = values
		row.note = "已手选 · " + p.sources()
		row.selected = row.ready()
		if plan.reviewLeft != nil {
			plan.reviewLeft.Update(func(n int) int { return max(0, n-1) })
		}
		plan.rev.Update(inc)
	} else {
		d := patchOn(p.track(), media.Patch{}, values)
		if err := d.patch.Validate(); err != nil {
			a.notice(err)
			return
		}
		if d.patch.Empty() {
			p.reason.Set("没有可暂存的差异")
			return
		}
		next := changeset{m.id: d}
		a.publish(next, "")
		a.refreshDrafts(next)
		a.c.Toast("已暂存手选结果，保存后写入文件")
	}
	a.popMatch.Set(nil)
}
