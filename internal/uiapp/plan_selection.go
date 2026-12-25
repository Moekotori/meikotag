package uiapp

import (
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (p *reviewPlan) selectableRow(i int) bool {
	r := &p.rows[i]
	return r.ready() && !r.needsReview() && (len(p.links) == 0 || p.links[i].Trusted)
}

// Use the same snapshot as the virtual list. Changing a checkbox must not
// change which rows a subsequent click on the header will affect.
func (p *reviewPlan) filteredSelection(a *App, ids []int) {
	// Pairing and rename warnings require an individual decision. Other
	// warnings can be reviewed together before changing the selection.
	review := len(p.links) == 0 && len(p.opt.groups) == 0 && p.opt.transfer == nil && p.opt.lyricList == nil
	eligible := func(i int) bool {
		r := &p.rows[i]
		return p.selectableRow(i) || review && r.caution != "" && r.rename.Warning == "" && r.ready()
	}
	type tally struct{ selected, total int }
	stats := ui.NewMemo(func() tally {
		p.rev.Get()
		p.editing.Get()
		selected, total := 0, 0
		for _, i := range ids {
			if eligible(i) {
				total++
				if p.rows[i].selected {
					selected++
				}
			}
		}
		return tally{selected, total}
	})
	selectAllBox("全选当前筛选结果", func() (int, int) {
		n := stats.Get()
		return n.selected, n.total
	}, func(on bool) {
		apply := func() {
			if a.plan.Peek() != p {
				return
			}
			for _, i := range ids {
				if eligible(i) {
					p.rows[i].selected = on
				}
			}
			p.rev.Update(inc)
		}
		if on && review {
			warnings, clears := map[string]bool{}, map[string]bool{}
			pending := 0
			for _, i := range ids {
				r := &p.rows[i]
				if !r.selected && eligible(i) && r.caution != "" {
					pending++
					warnings[r.caution] = true
					for k, values := range r.proposal.Tags {
						if !r.omitted[k] && len(values) == 0 {
							clears[displayField(k)] = true
						}
					}
				}
			}
			if pending > 0 {
				detail := strings.Join(slices.Sorted(maps.Keys(warnings)), "。")
				if len(clears) > 0 {
					detail += "。将清除「" + strings.Join(slices.Sorted(maps.Keys(clears)), "、") + "」"
				}
				a.ask("全选结果中有 "+count(pending)+" 首待核对，仍要勾选？", detail+"。确认后仅更新勾选。", "确认勾选", apply)
				return
			}
		}
		apply()
	}).Style(label).Tooltip("只调整当前筛选中的可用歌曲，保留筛选外的勾选")
	ui.Spacer()
	ui.Text(func() string {
		n := stats.Get()
		if n.total == 0 {
			return "暂无可全选项"
		}
		return count(n.selected) + " / " + count(n.total) + " 首可选"
	}).Style(caption)
}

func (p *reviewPlan) fieldSelection(a *App, i int, keys []string) {
	r := &p.rows[i]
	selectAllBox("全选字段", func() (int, int) {
		p.rev.Get()
		selected := 0
		for _, k := range keys {
			if !r.omitted[k] {
				selected++
			}
		}
		return selected, len(keys)
	}, func(on bool) {
		if on {
			var fields []string
			for _, k := range keys {
				if k != coverChange && r.omitted[k] && len(r.proposal.Tags[k]) == 0 {
					fields = append(fields, displayField(k))
				}
			}
			if len(fields) > 0 {
				a.ask("勾选本曲全部字段？", "其中将清除「"+strings.Join(fields, "、")+"」。", "勾选全部字段", func() {
					if a.plan.Peek() == p {
						p.chooseFields(i, keys, true)
					}
				})
				return
			}
		}
		p.chooseFields(i, keys, on)
	}).Style(caption, s.Width(108)).Tooltip("只调整当前歌曲的字段和封面")
}

func (p *reviewPlan) chooseFields(i int, keys []string, on bool) {
	r := &p.rows[i]
	if !on && r.omitted == nil {
		r.omitted = make(map[string]bool, len(keys))
	}
	for _, k := range keys {
		if on {
			delete(r.omitted, k)
			if target := r.gainTargets[k]; target != "" {
				delete(r.omitted, target)
			}
		} else {
			r.omitted[k] = true
		}
	}
	for old, target := range r.gainTargets {
		if r.omitted[target] {
			r.omitted[old] = true
		}
	}
	if p.opt.mode == actionsMode || p.opt.mode == artworkMode {
		if len(p.rows) == 1 {
			r.selected = r.ready()
		}
	} else {
		r.selected = r.selected && r.ready() || on && p.selectableRow(i)
	}
	p.rev.Update(inc)
}
