package uiapp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type sampleLine struct {
	title, field, from, to string
	changed, issue         bool
}
type sampleResult struct {
	head, problem string
	rows          []sampleLine
	failed        int
}

// Recompute the small sample on edits, without walking the rest of the
// library. Long fields and additional step results stay available in review.
func (a *App) ruleSample(req *sheetRequest, f *ruleForm) {
	source := a.fieldSource()
	ids := req.base
	if f.mode == actionsMode {
		ids = library.IDs(req.ids)
	}
	const size = 6
	start := ui.NewSignal(0)
	type sampleInput struct {
		v      recipe
		offset int
	}
	info := ui.NewSignal(&sampleResult{head: "正在读取示例…"})
	pending := ui.NewSignal(false)
	ui.Watch(func() *sampleInput { return &sampleInput{f.read(), start.Get()} }, func(input, _ *sampleInput) {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		pending.Set(true)
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(120 * time.Millisecond):
			}
			lo := input.offset
			page := library.IDs(ids.Copy(lo, min(lo+size, ids.Len())))
			reply := source.sample(ctx, page, input.v, lo)
			if ctx.Err() == nil {
				a.c.Post(func() {
					if ctx.Err() == nil {
						info.Set(reply)
						pending.Set(false)
					}
				})
			}
		}()
	})
	ui.Column().Style(s.NoShrink(true), s.Height(191), s.When(func() bool { return a.c.Size().Get().Height < 710 }, s.Height(127)), s.Radius(8), border, s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Background(mist), s.Padding(0, 14), s.Height(36), s.NoShrink(true), s.Gap(12), rowline).Children(func() {
			ui.Text("实时预览").Style(subhead, s.FontSize(13))
			if ids.Len() > size {
				ui.Row().Style(s.Gap(2)).Children(func() {
					tool("chevron-left", "上一组示例", func() { start.Set(max(0, start.Peek()-size)) }).Style(s.Width(24), s.Height(24)).Disabled(func() bool { return start.Get() == 0 })
					tool("chevron-right", "下一组示例", func() {
						if start.Peek()+size < ids.Len() {
							start.Set(start.Peek() + size)
						}
					}).Style(s.Width(24), s.Height(24)).Disabled(func() bool { return start.Get()+size >= ids.Len() })
				})
			}
			ui.Text(func() string { return info.Get().head }).Style(caption, grow, s.TextColor(blue), s.When(func() bool { return info.Get().failed > 0 }, s.TextColor(amber)))
			ui.Show(pending, func() { ui.Spinner().Style(s.Width(15), s.Height(15)) }, func() { ui.Text("仅供预览，尚未修改文件").Style(caption) })
		})
		ui.DynamicOn(info.Get, func(v *sampleResult) {
			if v.problem != "" {
				ui.Text(v.problem).Style(label, s.TextColor(amber), s.SingleLine(false), s.MaxLines(3), s.Padding(14)).Tooltip(v.problem)
				return
			}
			ui.ScrollView().Style(grow, s.Padding(0, 9, 0, 14)).Children(func() {
				for _, r := range v.rows {
					ui.Row().Style(s.Gap(12), s.Height(37), s.NoShrink(true), rowline).Children(func() {
						ui.Text(r.title).Style(label, s.FontSize(13), s.Width(s.Percent(23))).Tooltip(r.title)
						ui.Text(r.field).Style(caption, s.Width(s.Percent(17))).Tooltip(r.field)
						ui.Text(r.from).Style(caption, grow).Tooltip(r.from)
						if f.mode == actionsMode && r.changed {
							icon("arrow-right", 14).Style(s.TextColor(muted))
						} else {
							ui.Box().Style(s.Width(14))
						}
						color := muted
						if r.changed {
							color = blue
						}
						if r.issue {
							color = amber
						}
						ui.Text(r.to).Style(label, grow, s.TextColor(color), s.FontSize(13), s.FontWeight(s.Medium)).Tooltip(r.to)
					})
				}
			})
		})
	})
}

func (src fieldSource) sample(ctx context.Context, ids library.Order, v recipe, offset int) *sampleResult {
	var p *organize.Program
	var predicate *organize.Predicate
	var err error
	if v.Mode == filtersMode {
		if len(v.Rules.Where.Rows) == 0 {
			return &sampleResult{head: "需要条件", problem: "点击「添加条件」，选择要检查的字段。", failed: 1}
		}
		predicate, err = v.Rules.Where.Compile()
	} else {
		p, err = v.Rules.Compile()
	}
	if err != nil {
		return &sampleResult{head: "检查设置", problem: err.Error(), failed: 1}
	}
	out := &sampleResult{}
	matches := 0
	err = src.walk(ctx, ids, p != nil || predicate.NeedsTags(), func(t media.Summary, tags media.Tags, e error) error {
		line := sampleLine{title: t.DisplayTitle()}
		var patch media.Patch
		if e == nil && p != nil {
			patch, line.to, e = p.Apply(t, tags)
		}
		if e != nil {
			out.failed++
			line.issue = true
			line.field = "未能核对"
			line.to = e.Error()
		} else if p == nil {
			var key string
			line.changed, key = predicate.Evaluate(t, tags)
			line.field = displayField(key)
			line.from = first(columnText(organize.Values(t, tags, key)), "空白")
			line.to = "未命中"
			if line.changed {
				line.to = "符合条件"
				matches++
			}
		} else if !patch.Empty() {
			matches++
			keys := slices.Sorted(maps.Keys(patch.Tags))
			for _, k := range keys {
				row := sampleLine{title: line.title, field: displayField(k), changed: true}
				old := fieldText(k, organize.Values(t, tags, k))
				next := fieldText(k, patch.Tags[k])
				row.from, row.to = compareText(old, next)
				if len(patch.Tags[k]) == 0 {
					row.to = "清除字段"
					row.issue = true
				}
				out.rows = append(out.rows, row)
			}
			return nil
		}
		out.rows = append(out.rows, line)
		return nil
	})
	if err != nil {
		return &sampleResult{head: "示例读取失败", problem: err.Error(), failed: 1}
	}
	word := "符合条件"
	if p != nil {
		word = "有变化"
	}
	out.head = fmt.Sprintf("第 %d–%d 首中，%d 首%s", offset+1, offset+ids.Len(), matches, word)
	if out.failed > 0 {
		out.head += fmt.Sprintf("   ·   %d 首待核对", out.failed)
	}
	if ids.Len() == 0 {
		out.head = "暂无示例"
		out.problem = "没有可预览的曲目，请先调整搜索范围。"
	}
	// Bring useful changes into view when the first few tracks are complete.
	slices.SortStableFunc(out.rows, func(x, y sampleLine) int {
		if x.changed == y.changed {
			return 0
		}
		if x.changed {
			return -1
		}
		return 1
	})
	for i := range out.rows {
		out.rows[i].to = strings.ReplaceAll(out.rows[i].to, "\n", " ")
		out.rows[i].from = strings.ReplaceAll(out.rows[i].from, "\n", " ")
	}
	return out
}
