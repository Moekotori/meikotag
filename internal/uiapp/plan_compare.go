package uiapp

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

const clearWarning = "将清除字段，请核对后勾选"

// Keep row selection independent from field exclusions. Restoring a column
// must not reselect a track the user skipped or a row that needs review.
func (p *reviewPlan) toggleField(k string, skip bool) {
	for i := range p.rows {
		r := &p.rows[i]
		if _, ok := r.proposal.Tags[k]; !ok || r.problem != "" {
			continue
		}
		if skip {
			if r.omitted == nil {
				r.omitted = map[string]bool{}
			}
			r.omitted[k] = true
		} else {
			delete(r.omitted, k)
		}
	}
	p.rev.Update(inc)
}

func (p *reviewPlan) ruleFieldMenu(m *ui.Menu) {
	type stat struct{ total, used int }
	fields := map[string]stat{}
	for i := range p.rows {
		r := &p.rows[i]
		if r.problem != "" {
			continue
		}
		for k := range r.proposal.Tags {
			v := fields[k]
			v.total++
			if !r.omitted[k] {
				v.used++
			}
			fields[k] = v
		}
	}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		v := fields[k]
		action := "在全部曲目中跳过"
		if v.used < v.total {
			action = "恢复本字段的全部差异"
		}
		m.Item(fmt.Sprintf("%s    %d / %d", displayField(k), v.used, v.total)).Checked(v.used == v.total).Subtitle(action).OnClick(func() { p.toggleField(k, v.used == v.total) })
	}
}

func (r *planFile) ruleHint() string {
	keys := slices.Sorted(maps.Keys(r.proposal.Tags))
	for i, k := range keys {
		if r.omitted[k] {
			continue
		}
		before := r.original.Tags[k]
		if v, ok := r.before.patch.Tags[k]; ok {
			before = v
		}
		old, next := compareText(fieldText(k, before), fieldText(k, r.proposal.Tags[k]))
		if len(r.proposal.Tags[k]) == 0 {
			next = "清除"
		}
		n := 0
		for _, rest := range keys[i+1:] {
			if !r.omitted[rest] {
				n++
			}
		}
		more := ""
		if n > 0 {
			more = fmt.Sprintf("   +%d 项", n)
		}
		return strings.ReplaceAll(displayField(k)+"    "+old+" → "+next+more, "\n", " ")
	}
	return "已排除此曲全部差异"
}
func (p *reviewPlan) reviewChoices(a *App) {
	if p.opt.mode != actionsMode && p.opt.transfer == nil {
		return
	}
	available, removals := false, 0
	for i := range p.rows {
		r := &p.rows[i]
		if r.problem != "" || r.proposal.Empty() {
			continue
		}
		available = true
		if r.caution == clearWarning {
			removals++
		}
	}
	if !available {
		return
	}
	if removals > 0 {
		action("trash-2", "核对清除项", ghost, func() {
			var indices []int
			fields := map[string]bool{}
			for i := range p.rows {
				r := &p.rows[i]
				if r.caution != clearWarning || !r.ready() || r.selected {
					continue
				}
				n := 0
				for k, vs := range r.proposal.Tags {
					if !r.omitted[k] && len(vs) == 0 {
						fields[displayField(k)] = true
						n++
					}
				}
				if n > 0 {
					indices = append(indices, i)
				}
			}
			if len(indices) == 0 {
				a.c.Toast("没有尚未勾选的清除项")
				return
			}
			a.ask("勾选 "+count(len(indices))+" 首的清除操作？", "将清除「"+strings.Join(slices.Sorted(maps.Keys(fields)), "、")+"」。同一首的其他已启用修改会一并勾选，暂存前仍可取消。", "勾选清除项", func() {
				if a.plan.Peek() != p {
					return
				}
				for _, i := range indices {
					p.rows[i].selected = true
				}
				p.rev.Update(inc)
			})
		}).Style(smallStyle, s.TextColor(danger))
	}
	action("table-2", "按字段取舍", ghost, nil).Menu(p.ruleFieldMenu).Style(smallStyle).Tooltip("保留或排除整批中的某个字段")
}

func (r *planFile) needsReview() bool {
	return r.problem != "" || r.caution != "" || r.rename.Warning != ""
}
func (p *reviewPlan) reviewTotals() [3]int {
	totals := [3]int{len(p.rows), 0, 0}
	for i := range p.rows {
		r := &p.rows[i]
		if !r.proposal.Empty() && r.problem == "" {
			totals[1]++
		}
		if r.needsReview() {
			totals[2]++
		}
	}
	return totals
}

func reviewTabs(filter *ui.Signal[int], totals [3]int) {
	for i, label := range []string{"全部", "有变化", "待核对"} {
		action("", fmt.Sprintf("%s %d", label, totals[i]), ghost, func() { filter.Set(i) }).Style(smallStyle, s.Padding(0, 8),
			s.When(func() bool { return filter.Get() == i }, s.TextColor(blue), s.Background(tint))).Disabled(totals[i] == 0)
	}
}

// Only fetch original artwork for the visible comparison. Neither a stale
// path nor another track's late preview may be shown as the source image.
func (a *App) comparePictures(r *planFile, local media.Record, single bool) {
	side := float32(156)
	if single && ui.Untrack(a.c.Size().Get).Height >= 700 {
		side = 210
	}
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	type pair struct {
		before, after *ui.Bitmap
		warning       string
	}
	pics := ui.NewSignal[*pair](nil)
	next := r.proposal.Cover
	go func() {
		var v pair
		old := local.Cover
		if len(old) == 0 && local.HasCover {
			if stamp, err := media.FileStamp(local.Path); err == nil && stamp == local.Stamp {
				old, _ = media.ReadCover(local.Path)
				if end, err := media.FileStamp(local.Path); err != nil || end != stamp {
					old = nil
				}
			}
		}
		v.before = decodeFor(ctx, old, int(side)*2)
		if v.before == nil && local.HasCover {
			v.warning = "原图已变化或无法读取"
		}
		v.after = decodeFor(ctx, next, int(side)*2)
		if ctx.Err() == nil {
			a.c.Post(func() {
				if ctx.Err() == nil {
					pics.Set(&v)
				}
			})
		}
	}()
	ui.DynamicOn(pics.Get, func(v *pair) {
		row := ui.Row().Style(s.Height(side+20), s.NoShrink(true), s.Gap(12), s.Align(s.Center), s.Justify(s.Center), s.Radius(8), s.Background(mist))
		if v != nil && v.after != nil {
			row.Label("封面调整前后对比")
		}
		row.Children(func() {
			if v == nil {
				ui.Spinner()
				return
			}
			if v.before == nil {
				ui.Text(first(v.warning, "无原图")).Style(caption, s.Width(side), s.TextAlign(s.Center))
			} else {
				containedImage(v.before, side)
			}
			icon("arrow-right", 16).Style(s.TextColor(muted))
			containedImage(v.after, side)
		})
	})
}

func (a *App) reviewSong(r *planFile, art bool) {
	t := r.local()
	labelText := byline(t.Artist, t.Album)
	if disc := t.Tags.First("DISCNUMBER"); disc != "" {
		labelText += "  ·  碟 " + disc
	}
	if n := t.Tags.First("TRACKNUMBER"); n != "" {
		labelText += "  ·  音轨 " + n
	}
	ui.Row().Style(s.Gap(12), s.NoShrink(true), s.Height(49)).Children(func() {
		if art {
			a.thumbs.thumbnail(t.Summary, 44)
		}
		ui.Column().Style(grow, s.Gap(6)).Children(func() {
			ui.Text(filepath.Base(t.Path)).Style(subhead, s.SingleLine(true)).Tooltip(t.Path)
			ui.Text(labelText).Style(caption, s.SingleLine(true)).Tooltip(labelText)
		})
		if r.original.Path != "" {
			a.previewPhysical(r)
		}
		if len(r.proposal.Tags) > 0 {
			tag(count(len(r.proposal.Tags))+" 项修改", blue, tint)
		}
	})
}

// One file needs one decision per field. Omit the list and the second
// layer of checkboxes. Risky edits still start completely unchecked.
func (a *App) singleReview(p *reviewPlan, panel ui.Element) {
	r := &p.rows[0]
	if !r.selected && r.caution != "" {
		r.omitted = make(map[string]bool, len(r.proposal.Tags))
		for k := range r.proposal.Tags {
			r.omitted[k] = true
		}
	}
	heading, ico := "核对标签修改", "table-2"
	height := float32(min(620, 330+len(r.proposal.Tags)*55))
	if p.opt.mode == artworkMode {
		heading, ico = "核对封面", "image"
		if r.ready() {
			height = 568
		}
	}
	panel.Style(s.Width(744), s.MaxWidth(s.Percent(94)), s.Height(height), s.MaxHeight(s.Percent(93)), s.Padding(22), s.Gap(12), s.Radius(13), enter)
	close := func() { a.plan.Set(nil) }
	dialogTitle(ico, heading, close)
	ui.Box().Style(rule)
	ui.Column().Style(grow, s.Gap(12)).Children(func() { a.planDetails(p, 0) })
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		if p.opt.returnTo != nil {
			action("arrow-left", "返回调整", ghost, func() { close(); a.organizer.Set(p.opt.returnTo) }).Style(smallStyle)
		}
		if p.opt.backTo != nil {
			action("arrow-left", "返回调整", ghost, func() { close(); a.work.dialog.Set(p.opt.backTo) }).Style(smallStyle)
		}
		ui.Text("暂存后仍可撤销").Style(caption, grow)
		action("", "取消", button, close)
		action("check-check", "暂存所选", primary, func() { a.acceptPlan(p) }).Disabled(func() bool { return p.selectedCount() == 0 })
	})
}
