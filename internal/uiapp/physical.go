package uiapp

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

type physicalRequest struct {
	record           media.Record
	draft, candidate media.Patch
}

func (a *App) previewPhysical(r *planFile) {
	action("tags", "物理标签", ghost, func() { a.physical.Set(&physicalRequest{r.original, r.before.patch, r.patch()}) }).Style(smallStyle)
}
func (a *App) currentPhysical() {
	e := a.current.Peek()
	if e == nil || e.lyricsOnly || e.stale || a.writing.Peek() {
		a.c.Toast("请先打开未被外部修改的音频")
		return
	}
	a.physical.Set(&physicalRequest{record: e.record, draft: e.patch})
}
func (a *App) physicalDialog(req *physicalRequest, panel ui.Element) {
	panel.Style(s.Width(1020), s.Height(670), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(91)), s.Padding(22), s.Gap(13), s.Radius(13), enter)
	close := func() { a.physical.Set(nil) }
	dialogTitle("tags", "物理标签 · "+filepath.Base(req.record.Path), close)
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	state := ui.NewSignal[*media.PhysicalReport](nil)
	message := ui.NewSignal("正在核对原始字段…")
	go func() {
		r, err := media.Read(req.record.Path)
		if err == nil && (r.Stamp != req.record.Stamp || req.record.Revision != "" && req.record.Revision != r.Revision) {
			err = media.ErrChanged
		}
		var report media.PhysicalReport
		if err == nil {
			report, err = media.DescribePhysical(ctx, r, req.draft, req.candidate)
		}
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				message.Set(err.Error())
				return
			}
			state.Set(&report)
		})
	}()
	ui.DynamicOn(state.Get, func(r *media.PhysicalReport) {
		if r == nil {
			ui.Text(message.Get).Style(caption, s.MaxLines(3))
			return
		}
		query, edits := ui.NewSignal(""), ui.NewSignal(false)
		ui.Row().Style(s.Gap(14), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.TextInput(query).Label("筛选物理标签").Placeholder("搜索原始键、字段或内容").Style(fieldStyle, grow)
			ui.Checkbox(edits, "仅看变更或提醒")
			ui.Text("保存位置 · " + r.Destination).Style(label)
		})
		if r.Warning != "" {
			ui.Text(r.Warning).Style(caption, s.TextColor(amber), s.MaxLines(2))
		}
		type filter struct {
			q    string
			only bool
		}
		ui.DynamicOn(func() filter { return filter{strings.ToLower(strings.TrimSpace(query.Get())), edits.Get()} }, func(f filter) {
			var ids []int
			for i, x := range r.Fields {
				if f.only && x.Note == "" && x.Target == "" {
					continue
				}
				if f.q != "" && !strings.Contains(strings.ToLower(x.Key+" "+fieldName(x.Key)+" "+x.Source+" "+x.Original+" "+x.Draft+" "+x.Candidate), f.q) {
					continue
				}
				ids = append(ids, i)
			}
			if len(ids) == 0 {
				ui.Text("没有符合条件的字段").Style(caption)
				return
			}
			focus := ui.NewSignal(ids[0])
			ui.Row().Style(grow, border, s.Radius(8), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
				list := ui.List(ids, func(i int) int { return i }, func(i int, row ui.ListRow) {
					x := r.Fields[i]
					ui.Column().Style(s.Height(58), s.Padding(8, 13), s.Gap(3), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
						ui.Text(fieldName(x.Key)).Style(label, s.When(x.Note != "", s.TextColor(amber)), s.When(x.Target != "" && x.Note == "", s.TextColor(blue)))
						ui.Text(x.Source).Style(caption).Tooltip(x.Source)
					})
				})
				list.RowHeight(58).Select(focus).SelectionColor(tint).Style(s.Width(s.Percent(37))).Label("原始字段")
				ui.ScrollView().Style(grow, s.Padding(18), s.Gap(12)).Children(func() {
					ui.DynamicOn(focus.Get, func(i int) {
						if i < 0 || i >= len(r.Fields) {
							return
						}
						x := r.Fields[i]
						ui.Text(x.Key).Style(subhead).Tooltip(x.Key)
						for _, v := range [][2]string{{"物理来源", x.Source}, {"原始值", first(x.Original, "未写入")}, {"草稿", first(x.Draft, "无变更")}, {"当前候选", first(x.Candidate, "无变更")}, {"预计写入", first(x.Target, "保留原样")}} {
							ui.Column().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
								ui.Text(v[0]).Style(caption)
								ui.Text(v[1]).Style(label, s.SingleLine(false), s.MaxLines(6)).Tooltip(v[1])
							})
						}
						if x.Note != "" {
							ui.Text(x.Note).Style(caption, s.TextColor(amber), s.MaxLines(4))
						}
					})
				})
			})
		})
		ui.Text(fmt.Sprintf("%d 项 · 只读预览，原始长文本最多显示 4 KiB。具体写入结果以保存校验为准。", len(r.Fields))).Style(caption, s.MaxLines(2))
	})
}
