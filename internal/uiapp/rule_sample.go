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

type sampleResult struct {
	head, example string
	warning       bool
}

func (a *App) ruleSample(req *sheetRequest, f *ruleForm) {
	source := a.fieldSource()
	ids := req.base
	if f.mode == actionsMode {
		ids = library.IDs(req.ids)
	}
	ids = library.IDs(ids.Copy(0, min(6, ids.Len())))
	info := ui.NewSignal(sampleResult{head: "正在读取示例…"})
	ui.Watch(func() *recipe { v := f.read(); return &v }, func(v, _ *recipe) {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(130 * time.Millisecond):
			}
			reply := source.sample(ctx, ids, *v)
			if ctx.Err() == nil {
				a.c.Post(func() {
					if ctx.Err() == nil {
						info.Set(reply)
					}
				})
			}
		}()
	})
	ui.Column().Style(s.NoShrink(true), s.Height(79), s.Radius(7), s.Background(mist), s.Padding(12, 14), s.Gap(6)).Children(func() {
		ui.Text(func() string { return info.Get().head }).Style(subhead, s.FontSize(13), s.TextColor(blue), s.When(func() bool { return info.Get().warning }, s.TextColor(amber)))
		txt := func() string { return info.Get().example }
		ui.Text(txt).Style(label, s.FontSize(13), s.MaxLines(2)).Tooltip(txt)
	})
}
func (src fieldSource) sample(ctx context.Context, ids library.Order, v recipe) sampleResult {
	var p *organize.Program
	var predicate *organize.Predicate
	var err error
	if v.Mode == filtersMode {
		predicate, err = v.Rules.Where.Compile()
	} else {
		p, err = v.Rules.Compile()
	}
	if err != nil {
		return sampleResult{"检查设置", err.Error(), true}
	}
	matches, failed := 0, 0
	example, issue := "", ""
	err = src.walk(ctx, ids, p != nil || predicate.NeedsTags(), func(t media.Summary, tags media.Tags, e error) error {
		var patch media.Patch
		if e == nil && p != nil {
			patch, _, e = p.Apply(t, tags)
		}
		if e != nil {
			failed++
			if issue == "" {
				issue = e.Error()
			}
			return nil
		}
		if p == nil {
			if predicate.Match(t, tags) {
				matches++
				if example == "" {
					example = "符合条件 · " + t.DisplayTitle()
				}
			}
		} else if !patch.Empty() {
			matches++
			if example == "" {
				k := slices.Sorted(maps.Keys(patch.Tags))[0]
				old := first(fieldText(k, tags[k]), "空")
				next := first(fieldText(k, patch.Tags[k]), "清除")
				example = displayField(k) + "     " + old + "   →   " + next + "    ·    " + t.DisplayTitle()
			}
		}
		return nil
	})
	if err != nil {
		return sampleResult{"示例读取失败", err.Error(), true}
	}
	word := "符合条件"
	if p != nil {
		word = "有变化"
	}
	title := fmt.Sprintf("抽看前 %d 首   ·   %d 首%s", ids.Len(), matches, word)
	if failed > 0 {
		title += fmt.Sprintf("   ·   %d 首待核对", failed)
	}
	example = first(example, first(issue, "这些示例没有命中，其他歌曲仍会按同样的条件核对。"))
	return sampleResult{title, strings.ReplaceAll(example, "\n", " "), failed > 0}
}
