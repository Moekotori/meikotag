package uiapp

import (
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *reviewPlan) visibleRows(show int, workbench bool) []int {
	if show == 0 {
		ids := make([]int, len(p.rows))
		for i := range ids {
			ids[i] = i
		}
		return ids
	}
	var ids []int
	for i := range p.rows {
		r := &p.rows[i]
		var include bool
		switch show {
		case 1:
			include = !r.proposal.Empty() && r.problem == ""
		case 2:
			include = r.needsReview() || len(p.links) > 0 && !p.links[i].Trusted || !workbench && !r.ready()
		case 3:
			include = strings.HasPrefix(r.note, reviewPrefix)
		}
		if include {
			ids = append(ids, i)
		}
	}
	return ids
}

func (p *reviewPlan) reviewList(a *App, which *ui.Signal[int], totals [3]int, workbench bool) {
	ui.Column().Style(s.Width(s.Percent(43)), s.Background(mist), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line)).Children(func() {
		ui.Row().Style(s.Height(41), s.NoShrink(true), s.Padding(0, 12), rowline).Children(func() {
			if workbench {
				reviewTabs(which, totals)
			} else if p.reviewLeft != nil {
				p.matchTabs(which)
			} else {
				ui.Text("本地文件").Style(caption, grow)
				ui.Checkbox(p.onlyProblems, "仅看待核对").Tooltip("显示无法处理、未配对或不确定的行")
			}
		})
		// Refresh filtered rows on manual confirmation, not on every
		// checkbox change. Leave the unfiltered list's scroll intact.
		ui.DynamicOn(func() [2]int {
			if p.reviewLeft != nil && which.Get() != 0 {
				return [2]int{which.Get(), p.reviewLeft.Get()}
			}
			if workbench {
				return [2]int{which.Get()}
			}
			if p.onlyProblems.Get() {
				return [2]int{2}
			}
			return [2]int{}
		}, func(filter [2]int) {
			ids := p.visibleRows(filter[0], workbench)
			if len(ids) == 0 {
				ui.Text("没有待核对项").Style(caption, s.Padding(18))
				if workbench || p.reviewLeft != nil {
					p.focus.Set(-1)
				}
				return
			}
			if !slices.Contains(ids, p.focus.Peek()) {
				p.focus.Set(ids[0])
			}
			ui.Row().Style(s.Height(34), s.NoShrink(true), s.Padding(0, 11), rowline).Children(func() {
				p.filteredSelection(a, ids)
			})
			list := ui.List(ids, func(i int) int { return i }, p.renderPlanRow)
			list.RowHeight(62).Select(p.focus).SelectionColor(tint).Style(grow).Label("待处理文件")
		})
	})
}

func (p *reviewPlan) renderPlanRow(i int, row ui.ListRow) {
	r := &p.rows[i]
	name := filepath.Base(r.original.Path)
	ui.Row().Style(s.Height(62), s.Padding(0, 11), s.Gap(9), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
		selected := ui.NewSignal(r.selected && r.ready())
		ui.Watch(func() bool { p.rev.Get(); p.editing.Get(); return r.selected && r.ready() }, func(v, _ bool) { selected.Set(v) })
		ui.Checkbox(selected, "").Label("勾选文件 " + name).OnChange(func() { p.choose(i, selected.Peek()) }).Disabled(func() bool { p.rev.Get(); p.editing.Get(); return !r.ready() })
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Text(name).Style(label).Tooltip(r.original.Path)
			tip := func() string { return p.rowTip(i) }
			ui.Text(tip).Style(caption, s.When(func() bool {
				p.rev.Get()
				return r.problem != "" || r.caution != "" || strings.HasPrefix(r.note, reviewPrefix) || r.rename.Warning != "" || len(p.links) > 0 && !p.links[i].Trusted
			}, s.TextColor(amber))).Tooltip(tip)
		})
		icon("chevron-right", 14).Style(s.TextColor(muted))
	})
}

func (p *reviewPlan) rowTip(i int) string {
	r := &p.rows[i]
	p.rev.Get()
	p.editing.Get()
	if r.caution != "" {
		return r.caution
	}
	if r.problem != "" {
		return r.problem
	}
	if p.opt.mode == actionsMode && !r.proposal.Empty() {
		return r.ruleHint()
	}
	if p.opt.mode == artworkMode {
		return first(r.note, "无差异")
	}
	if len(p.links) > 0 && p.links[i].Index >= 0 {
		return r.note + "  ·  " + first(r.proposal.Tags.First("TITLE"), p.opt.tracks[p.links[i].Index].Tags.First("TITLE"))
	}
	if r.rename.To != "" {
		if r.rename.Warning != "" {
			return "有未核对的歌单，请检查"
		}
		return "→  " + r.note
	}
	if !r.ready() {
		return first(r.note, "无差异")
	}
	return first(r.note, "修改标签") + "  ·  " + first(r.proposal.Tags.First("TITLE"), r.original.DisplayTitle())
}
