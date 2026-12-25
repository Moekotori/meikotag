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
	"meikotag/internal/organize"
)

func (p *reviewPlan) selectedCount() int {
	p.rev.Get()
	p.editing.Get()
	n := 0
	for i := range p.rows {
		if p.rows[i].selected && p.rows[i].ready() {
			n++
		}
	}
	return n
}
func (p *reviewPlan) choose(i int, on bool) {
	r := &p.rows[i]
	r.selected = on && r.ready()
	p.rev.Update(inc)
}

func (p *reviewPlan) replace(i, j int) {
	old := slices.Clone(p.links)
	organize.Assign(p.links, i, j)
	for n, l := range p.links {
		if n == i || l != old[n] {
			p.pairRow(n)
		}
	}

	p.rev.Update(inc)
}

// An explicit order suggestion only fills unused slots. Each such row
// remains opt-in, even after "select all usable".
func (p *reviewPlan) suggestOrder() {
	used := make([]bool, len(p.opt.tracks))
	for _, l := range p.links {
		if l.Index >= 0 {
			used[l.Index] = true
		}
	}
	j := 0
	for i, l := range p.links {
		if l.Index >= 0 || p.rows[i].problem != "" {
			continue
		}
		for j < len(used) && used[j] {
			j++
		}
		if j == len(used) {
			break
		}
		p.links[i] = organize.Link{Index: j, Reason: "列表顺序，请核对"}
		p.pairRow(i)
		j++
	}
	p.rev.Update(inc)
}

func (a *App) planDialog(p *reviewPlan, panel ui.Element) {
	workbench := p.opt.mode == actionsMode || p.opt.mode == artworkMode
	if workbench && len(p.rows) == 1 {
		a.singleReview(p, panel)
		return
	}
	which := ui.NewSignal(0)
	var totals [3]int
	if workbench {
		totals = p.reviewTotals()
		if tab := a.choices.ReviewTab; tab > 0 && tab < len(totals) && totals[tab] > 0 {
			which.Set(tab)
		}
		remember(a, which, &a.choices.ReviewTab)
	} else if p.opt.batch != nil && p.opt.batch.source == webSource && p.initMatchReview() {
		// Keep the review filter local to this batch.
		ui.Watch(p.reviewLeft.Get, func(left, _ int) {
			if left == 0 && which.Peek() == 3 {
				which.Set(0)
			}
		})
	} else if p.opt.transfer == nil && p.opt.batch == nil {
		p.onlyProblems.Set(a.choices.OnlyProblems)
		remember(a, p.onlyProblems, &a.choices.OnlyProblems)
	}
	panel.Style(s.Width(1080), s.MaxWidth(s.Percent(94)), s.Height(716), s.MaxHeight(s.Percent(91)), s.Padding(22), s.Gap(13), s.Radius(13), enter)
	close := func() {
		a.plan.Set(nil)
		if p.opt.collection != nil {
			a.showCollection(p.opt.collection)
		}
	}
	title := modeLabel(p.opt.mode) + "  ·  核对差异"
	if j := p.opt.batch; j != nil && j.confirmation != nil {
		title = "保存全部草稿  ·  核对差异"
		if j.confirmation.selected {
			title = "保存所选草稿  ·  核对差异"
		}
	}
	if p.opt.returnTo != nil {
		title = p.opt.returnTo.mode + "  ·  核对差异"
	}
	if p.more() > 0 {
		title += "  ·  后续还有 " + count(p.more()) + " 首"
	}
	dialogTitle("table-2", title, close)

	a.planToolbar(p, close)
	ui.Row().Style(grow, border, s.Radius(8), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
		p.reviewList(which, totals, workbench)
		ui.Column().Style(grow, s.Gap(12), s.Padding(16)).Children(func() {
			ui.DynamicOn(func() [2]int { return [2]int{p.focus.Get(), p.rev.Get()} }, func(state [2]int) {
				i := state[0]
				if i < 0 || i >= len(p.rows) {
					return
				}
				a.planDetails(p, i)
			})
		})
	})
	a.planFooter(p, close)
}

func (p *reviewPlan) swapTrackCredits() {
	for _, track := range p.opt.tracks {
		if track.Tags.First("ARTIST") != "" {
			track.Tags["TITLE"], track.Tags["ARTIST"] = track.Tags["ARTIST"], track.Tags["TITLE"]
		}
	}
	files := make([]media.Record, len(p.rows))
	for i := range files {
		files[i] = p.rows[i].local()
	}
	p.pairTracks(files)
	p.rev.Update(inc)
}

func (a *App) planToolbar(p *reviewPlan, close func()) {
	skippedDrafts := 0
	if j := p.opt.batch; j != nil && !j.drafts && len(p.opt.pending) > 0 {
		for i := range p.rows {
			row := &p.rows[i]
			if _, ok := p.opt.pending[row.original.ID]; ok && row.problem == "" && row.proposal.Empty() {
				skippedDrafts++
			}
		}
	}
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			summary := fmt.Sprintf("已勾选 %d / %d 首", p.selectedCount(), len(p.rows))
			if skippedDrafts > 0 {
				summary += fmt.Sprintf(" · %d 首已有草稿，已跳过", skippedDrafts)
			}
			if p.opt.mode == renameMode {
				summary += p.linkSummary()
			}
			if len(p.links) > 0 {
				n := 0
				for _, l := range p.links {
					if l.Index >= 0 {
						n++
					}
				}
				summary += fmt.Sprintf("   ·   曲目表 %d 首，剩余 %d 首", len(p.opt.tracks), len(p.opt.tracks)-n)
			}
			return summary
		}).Style(subhead, grow)
		if len(p.links) > 0 {
			a.missingTracksMenu(p)
			action("list-music", "顺序建议", ghost, p.suggestOrder).Style(smallStyle).Tooltip("为未配对的文件按顺序分配剩余曲目，逐行确认后才会暂存")
			action("arrow-up-down", "互换曲名与艺术家", ghost, p.swapTrackCredits).Style(smallStyle).Tooltip("对整张曲目表互换，重新配对并重置手动调整")
		}
		if p.opt.collection != nil {
			action("arrow-left", "返回结果", ghost, close).Style(smallStyle)
		} else if p.opt.returnTo != nil {
			action("arrow-left", "返回调整", ghost, func() { close(); a.organizer.Set(p.opt.returnTo) }).Style(smallStyle)
		} else if p.opt.backTo != nil {
			action("arrow-left", "返回调整", ghost, func() { close(); a.work.dialog.Set(p.opt.backTo) }).Style(smallStyle)
		} else if p.opt.batch != nil && p.opt.batch.form != nil {
			action("arrow-left", "返回调整", ghost, func() { close(); a.batch.Set(&p.opt.batch.batchPanel) }).Style(smallStyle)
		} else if j := p.opt.batch; j != nil && j.confirmation != nil {
			action("arrow-left", "返回保存范围", ghost, func() { close(); a.batch.Set(&j.batchPanel) }).Style(smallStyle)
		}
		p.reviewChoices(a)
		action("check-check", "勾选可用项", ghost, func() {
			for i := range p.rows {
				r := &p.rows[i]
				r.selected = r.ready() && r.caution == "" && r.rename.Warning == "" && (len(p.links) == 0 || p.links[i].Trusted)
			}
			p.rev.Update(inc)
		}).Style(smallStyle).Tooltip("跳过有冲突和配对不确定的行")
		action("x", "取消全选", ghost, func() {
			for i := range p.rows {
				p.rows[i].selected = false
			}
			p.rev.Update(inc)
		}).Style(smallStyle)
	})
}

func (a *App) planFooter(p *reviewPlan, close func()) {
	if p.opt.batch != nil {
		a.batchFooter(p, close)
		return
	}
	hint := keyText("保存前可用 Ctrl+Z 撤销整组修改。")
	ok := "暂存所选"
	if p.opt.mode == renameMode {
		hint = "确认后一起改名并更新歌单路径。歌单原件保存在各自目录的 .meikotag-backups 中。"
		ok = "确认重命名"
	}
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(hint).Style(caption, grow, s.MaxLines(2))
		if p.more() > 0 {
			ok = "暂存所选并继续"
			action("", "跳过本批", ghost, func() { a.nextReviewPage(p) }).Tooltip("本批不暂存，继续核对后续曲目")
		}
		action("", "取消", button, close)
		accept := func() { a.acceptPlan(p) }
		none := func() bool { return p.selectedCount() == 0 }
		if p.opt.mode == renameMode {
			action("check-check", ok, primary, accept).Disabled(none)
		} else {
			dialogAction("check-check", ok, accept, none)
		}
	})
}

func (a *App) batchFooter(p *reviewPlan, close func()) {
	drafts := p.opt.batch.drafts
	n := ui.NewMemo(p.selectedCount).Get
	none := func() bool { return n() == 0 }
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		a.backupNote()
		ui.Spacer()
		stage := "存为草稿"
		if p.more() > 0 {
			stage = "存为草稿并继续"
			action("", "跳过本批", ghost, func() { a.nextReviewPage(p) })
		}
		action("", "取消", ghost, close)
		if !drafts {
			accept := func() { a.acceptPlan(p) }
			dialogSubmit(accept, none)
			action("", stage, button, accept).Disabled(none).Tooltip(keyText("存为草稿  ·  Ctrl+Enter"))
		}
		// Only an explicit click on this button can write. Ctrl+Enter is
		// reserved for staging, even when the primary action is Save.
		ui.Button(func() string {
			if p.more() > 0 {
				return "保存本批 " + count(n()) + " 首并继续"
			}
			return "保存所选 " + count(n()) + " 首"
		}).Style(primary, s.NoShrink(true)).Disabled(none).OnClick(func() { a.commitPlan(p, !drafts) })
	})
}

func (a *App) planDetails(p *reviewPlan, i int) {
	r := &p.rows[i]
	workbench := p.opt.mode == actionsMode || p.opt.mode == artworkMode
	if workbench && r.problem == "" {
		a.reviewSong(r, p.opt.mode == actionsMode)
	} else {
		ui.Row().Style(s.Gap(7), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Text(filepath.Base(r.original.Path)).Style(subhead, grow).Tooltip(r.original.Path)
			if r.original.Path != "" && r.problem == "" {
				a.previewPhysical(r)
			}
		})
	}
	if r.problem != "" {
		ui.Text(r.problem).Style(label, s.TextColor(amber), s.MaxLines(4)).Tooltip(r.problem)
		return
	}
	if len(p.links) > 0 {
		l := p.links[i]
		ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
			ui.Text(r.note).Style(label, grow, s.When(!l.Trusted, s.TextColor(amber)))
			action("arrow-up-down", "换曲或跳过", button, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
				m.Item("跳过此文件").OnClick(func() { p.replace(i, -1) })
				entries := func(menu *ui.Menu, start, end int) {
					for j := start; j < end; j++ {
						t := p.opt.tracks[j]
						menu.Item(fmt.Sprintf("%d   %s", j+1, t.Tags.First("TITLE"))).Subtitle(first(t.Tags.First("ARTIST"), "未知艺术家") + "  " + timeCode(t.Millis)).Checked(l.Index == j).OnClick(func() { p.replace(i, j) })
					}
				}
				n := len(p.opt.tracks)
				if n <= 20 {
					entries(m, 0, n)
				} else {
					for start := 0; start < n; start += 20 {
						firstRow, end := start, min(start+20, n)
						m.Submenu(fmt.Sprintf("%d – %d", firstRow+1, end), func(sub *ui.Menu) { entries(sub, firstRow, end) })
					}
				}
			})
			for _, by := range []int{-1, 1} {
				next := i + by
				ico, tip := "arrow-up", "与上一行互换"
				if by > 0 {
					ico, tip = "arrow-down", "与下一行互换"
				}
				tool(ico, tip, func() {
					p.links[i], p.links[next] = p.links[next], p.links[i]
					for _, j := range []int{i, next} {
						p.links[j].Reason = "手动交换"
						p.links[j].Trusted = p.links[j].Index >= 0
						p.pairRow(j)
					}

					p.rev.Update(inc)
				}).Disabled(next < 0 || next >= len(p.links) || next >= 0 && next < len(p.rows) && p.rows[next].problem != "")
			}
		})
		if l.Index >= 0 {
			t := p.opt.tracks[l.Index]
			info := fmt.Sprintf("曲目 %d  ·  %s", l.Index+1, t.Tags.First("TITLE"))
			if t.Millis > 0 {
				info += "   " + timeCode(t.Millis)
			}
			if r.original.Millis > 0 {
				info += "   /   本地 " + timeCode(r.original.Millis)
			}
			ui.Text(info).Style(caption).Tooltip(info)
			p.workMenu(i, l.Index)
		}
	}
	if r.tone != nil {
		a.toneControls(p, r)
	}
	if p.opt.mode == renameMode {
		showLinkedRename(r.rename)
		return
	}
	if r.proposal.Empty() {
		ui.Text(first(r.note, "没有可应用的差异")).Style(caption, s.MaxLines(3))
		if p.opt.batch != nil && p.opt.batch.source == webSource && strings.HasPrefix(r.note, reviewPrefix) {
			action("search", "手选匹配", gentle, func() { a.reviewPlanMatch(p, i) }).Style(s.AlignSelf(s.Start))
		}
		return
	}
	if r.caution != "" {
		ui.Text(r.caution).Style(label, s.TextColor(amber), s.MaxLines(2))
	}
	local := r.local()
	saving := p.opt.mode == saveMode
	if saving {
		local = r.original
	}
	if !workbench && len(p.links) == 0 && r.note != "" {
		ui.Text(r.note).Style(caption, s.MaxLines(2)).Tooltip(r.note)
	}
	ui.Row().Style(s.Gap(9), rowline, s.Height(31), s.NoShrink(true)).Children(func() {
		ui.Text("字段").Style(caption, s.Width(108))
		ui.Text("原值").Style(caption, grow)
		ui.Text("新值").Style(caption, grow)
	})
	keys := slices.Sorted(maps.Keys(r.proposal.Tags))
	slices.SortStableFunc(keys, func(k, l string) int { return priorityField(k) - priorityField(l) })
	if r.proposal.ChangeCover {
		keys = append(keys, coverChange)
	}
	ui.ScrollView().Style(grow, s.Gap(9)).Children(func() {
		for _, k := range keys {
			name := fieldName(k)
			old, next := compareText(fieldText(k, local.Tags[k]), fieldText(k, r.proposal.Tags[k]))
			if k == coverChange {
				name = "封面"
				old = coverDescription(local.Cover, local.HasCover)
				if len(local.Cover) == 0 && local.HasCover && r.coverInfo != "" {
					old = r.coverInfo
				}
				next = coverDescription(r.proposal.Cover, false)
				if r.proposal.Pictures != nil {
					next = gallerySummary(r.proposal.Pictures)
				}
			} else if len(r.proposal.Tags[k]) == 0 {
				next = "清除字段"
			}
			ui.Row().Style(s.Gap(9), s.NoShrink(true), s.MinHeight(38)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Width(108), s.NoShrink(true)).Children(func() {
					if !saving {
						on := ui.NewSignal(!r.omitted[k])
						ui.Checkbox(on, "").Label("保留修改 " + name).OnChange(func() {
							if r.omitted == nil {
								r.omitted = map[string]bool{}
							}
							r.omitted[k] = !on.Peek()
							for old, dest := range r.gainTargets {
								if dest == k && r.omitted[k] {
									r.omitted[old] = true
								}
							}
							if dest := r.gainTargets[k]; dest != "" && on.Peek() {
								r.omitted[dest] = false
							}
							if workbench {
								if len(p.rows) == 1 {
									r.selected = r.ready()
								}
								p.rev.Update(inc)
							} else {
								p.choose(i, r.selected || on.Peek() && r.caution == "")
							}
						})
					}
					ui.Text(name).Style(label, grow).Tooltip(k)
				})
				ui.Text(old).Style(caption, grow, s.SingleLine(false), s.MaxLines(3)).Tooltip(old)
				if !saving && len(p.links) > 0 && k != coverChange && !media.IsLyrics(k) {
					val := ui.NewSignal(fieldText(k, r.proposal.Tags[k]))
					ui.TextInput(val).Label("调整"+name).Style(fieldStyle, grow, s.Height(33)).OnChange(func() {
						values := fieldValues(k, val.Peek())
						if len(values) == 0 || slices.Equal(values, local.Tags[k]) {
							delete(r.proposal.Tags, k)
						} else {
							r.proposal.Tags[k] = values
						}
						p.editing.Update(inc)
					})
				} else {
					ui.Text(next).Style(label, grow, s.TextColor(blue), s.SingleLine(false), s.MaxLines(3)).Tooltip(next)
				}
			})
			if k == coverChange && len(r.proposal.Cover) > 0 {
				if p.opt.mode == artworkMode || p.opt.transfer != nil {
					a.comparePictures(r, local, len(p.rows) == 1)
					continue
				}
				ctx, cancel := context.WithCancel(a.ctx)
				ui.OnCleanup(cancel)
				pic := ui.NewSignal[*ui.Bitmap](nil)
				ui.DynamicOn(pic.Get, func(b *ui.Bitmap) { albumImage(b, 122, 6) })
				data := r.proposal.Cover
				go func() {
					b := decodeFor(ctx, data, 260)
					if ctx.Err() == nil {
						a.c.Post(func() {
							if ctx.Err() == nil {
								pic.Set(b)
							}
						})
					}
				}()
			}
		}
	})
	if !saving && len(p.links) > 0 {
		ui.Text("可以修改新值。清空后保留原字段。").Style(caption)
	}

}
