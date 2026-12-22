package uiapp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type batchPanel struct {
	targets trackSet
	scope   string
	drafts  bool
}
type jobReport struct {
	library.BatchStats
	Issue string
}

func (a *App) batchEdit() {
	targets := a.selectedSet()
	if targets.n > 0 {
		a.batch.Set(&batchPanel{targets: targets})
	}
}
func (a *App) batchMatch(scope string) {
	targets := a.selectedSet()
	if targets.n > 0 {
		a.batch.Set(&batchPanel{targets: targets, scope: scope})
	}
}
func (a *App) saveAll() {
	if len(a.drafts) == 0 || !a.canWrite() {
		return
	}
	ids := a.dirty.PeekKeys()
	slices.Sort(ids)
	a.batch.Set(&batchPanel{targets: sliceSet(ids), drafts: true})
}

type job struct {
	batchPanel
	source            string
	threshold         int
	emptyOnly, backup bool
	values            media.Tags
	pending           map[int64]draft
	parallel          int
	force             bool
	previous          library.BatchStats
	retry             bool
	item              library.WorkItem
	reads, art        chan struct{}
}

func (a *App) batchDialog(p *batchPanel, panel ui.Element) {
	panel.Style(s.Width(550), s.MaxHeight(s.Percent(90)), s.Gap(16), s.Padding(23), s.Radius(17), enter)
	heading := "批量编辑"
	if p.drafts {
		heading = "保存全部草稿"
	} else if p.scope != "" {
		heading = "批量补全"
	}
	dialogTitle("sliders-horizontal", heading, func() { a.batch.Set(nil) })
	ui.Text("将处理 " + count(p.targets.n) + " 首歌曲").Style(subhead)
	fields := map[string]*ui.Signal[string]{}
	scope := ui.NewSignal(p.scope)
	source := ui.NewSignal(webSource)
	empty := ui.NewSignal(a.emptyOnly.Peek())
	skipDone := ui.NewSignal(true)
	if p.drafts {
		ui.Text("只写入各首歌曲的草稿差异。写入失败的草稿将继续保留。").Style(label)
	} else if p.scope != "" {
		ui.Row().Style(s.Gap(7)).Children(func() {
			ui.Text("来源").Style(label, s.Width(46))
			for _, opt := range []scopeChoice{{webSource, "联网匹配"}, {echoSource, "ECHO 曲库"}, {fileSource, "同名歌词"}} {
				action("", opt.name, ghost, func() {
					source.Set(opt.id)
					if opt.id == fileSource {
						scope.Set(match.OnlyLyrics)
					}
					if opt.id == echoSource && scope.Peek() == match.OnlyCover {
						scope.Set(match.All)
					}
				}).Style(smallStyle, s.When(func() bool { return source.Get() == opt.id }, s.TextColor(blue), s.Background(tint)))
			}
		})
		ui.DynamicOn(source.Get, func(selected string) {
			options := scopes
			info := fmt.Sprintf("只接受匹配度 ≥ %d%% 且无歧义的首选结果。文件名推断、版本冲突或时长证据不足的曲目会跳过。", a.threshold.Peek())
			if selected == echoSource {
				options = scopes[:3]
				info = "从关联的 ECHO 曲库读取标签和歌词，保留原曲库。多个来源、路径变动或尚有写入任务时跳过。"
			} else if selected == fileSource {
				options = nil
				info = "内嵌与歌曲同名的歌词。.tlrc 载入翻译，.rlrc 载入罗马音。保留源文件，遇到同轨多份歌词时跳过。"
			}
			if len(options) > 0 {
				ui.Row().Style(s.Gap(7)).Children(func() {
					ui.Text("范围").Style(label, s.Width(46))
					for _, opt := range options {
						action("", opt.name, ghost, func() { scope.Set(opt.id) }).Style(smallStyle, s.When(func() bool { return scope.Get() == opt.id }, s.TextColor(blue), s.Background(tint)))
					}
				})
			}
			ui.Text(info).Style(s.FontSize(13), s.TextColor(body), s.LineHeight(1.55))
			if selected == webSource {
				ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
					ui.Checkbox(skipDone, "跳过已补全").Tooltip("同一来源和范围，文件未更改时跳过。取消勾选可重新匹配。")
					ui.Spacer()
					a.parallelPicker()
				})
			}
		})
		ui.Checkbox(empty, "只填入空字段")
	} else {
		ui.Text("未填写的字段保持原值。艺术家、流派支持中文分号「；」多值。").Style(caption)
		for _, pair := range [][2]string{{"ARTIST", "ALBUMARTIST"}, {"ALBUM", "GENRE"}, {"DATE", "DISCNUMBER"}, {"COMPOSER", "LYRICIST"}, {"LABEL", "COPYRIGHT"}} {
			ui.Row().Style(s.Gap(10)).Children(func() {
				for _, k := range pair {
					v := ui.NewSignal("")
					fields[k] = v
					ui.TextInput(v).Placeholder(fieldName(k)).Label("批量"+fieldName(k)).Style(fieldStyle, grow)
				}
			})
		}
		ui.Checkbox(empty, "只填入空字段")
	}
	ui.Box().Style(rule)
	note := "会写入本地文件，保留上一版备份。"
	if !a.backup.Peek() {
		note = "已关闭备份，写入后不能恢复上一版。"
	}
	if !p.drafts {
		note += "含未保存草稿的曲目将跳过。"
	}
	ui.Text(note).Style(s.FontSize(13), s.TextColor(amber), s.LineHeight(1.55))
	ui.Row().Style(s.Gap(9), s.Justify(s.End)).Children(func() {
		if p.scope == "" && !p.drafts {
			action("cloud-download", "批量补全…", ghost, func() { a.batch.Set(&batchPanel{targets: p.targets, scope: match.All}) }).Style(s.TextColor(blue))
			ui.Spacer()
		}
		action("", "取消", button, func() { a.batch.Set(nil) })
		action("save-all", "确认写入", primary, func() {
			if !a.canWrite() {
				return
			}
			work := job{batchPanel: *p, parallel: a.parallel.Peek(), force: !skipDone.Peek(), threshold: a.threshold.Peek(), emptyOnly: empty.Peek(), backup: a.backup.Peek(), values: media.Tags{}}
			work.scope = scope.Peek()
			work.source = source.Peek()
			for k, v := range fields {
				if t := fieldValues(k, v.Peek()); len(t) != 0 {
					work.values[k] = t
				}
			}
			if work.scope == "" && !p.drafts && len(work.values) == 0 {
				a.c.Toast("请填写需要修改的字段")
				return
			}

			a.batch.Set(nil)
			a.runJob(work)
		})
	})
}
func (a *App) process(ctx context.Context, t media.Summary, j job) (string, bool, error) {
	pending, ok := j.pending[t.ID]
	if !ok && j.item.HasDraft {
		pending = draft{onDisk: true}
		ok = true
	}
	if !j.drafts && ok {
		return "已有未保存的草稿", false, nil
	}
	if j.drafts && !ok {
		return "没有草稿", false, nil
	}
	if j.item.Revision != "" && j.item.Size == t.Size && j.item.Modified == t.Modified && media.SameToken(t.Path, j.item.Token) {
		return "已补全 · 文件未变", false, nil
	}
	if j.reads != nil {
		select {
		case j.reads <- struct{}{}:
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
	r, err := media.Read(t.Path)
	if j.reads != nil {
		<-j.reads
	}
	if err != nil {
		return "", false, err
	}
	r.ID = t.ID
	if j.item.Revision != "" && j.item.Revision == r.Revision && j.item.Size == r.Size && j.item.Modified == r.Modified {
		return "已补全 · 文件未变", false, nil
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	r.CompactArtwork()
	if t.Modified >= 0 && r.Stamp != t.Stamp && !ok {
		return "", false, media.ErrChanged
	}
	var patch media.Patch
	note := ""
	profile := j.profile()
	partial := ""
	switch {
	case j.drafts:
		if pending.onDisk {
			pending, err = a.readDraft(ctx, t.ID)
			if err != nil {
				return "", false, err
			}
		}
		if r.Stamp != pending.stamp || pending.revision != "" && pending.revision != r.Revision {
			return "", false, media.ErrChanged
		}
		patch = pending.patch
	case j.source == fileSource || j.source == echoSource:
		patch, note, err = a.offlinePatch(ctx, r, j)
		if err != nil {
			return "", false, err
		}
		if patch.Empty() {
			return note + " · 未写入", false, nil
		}
	case j.scope != "":
		if r.Format == media.SACD {
			return "整碟镜像不自动匹配单曲", false, nil
		}
		if j.emptyOnly && match.Covered(j.scope, r) {
			return "已有内容", false, nil
		}
		var fallback media.Tags
		if r.Title == "" || r.Artist == "" {
			if info := a.db.EchoDetails(ctx, t.ID); len(info) > 0 && info[0].Warning == "" {
				fallback = info[0].Tags
			}
		}
		result := a.online.SearchBatch(ctx, matchQuery(r, fallback), j.scope, j.threshold)
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		if len(result.List) == 0 && len(result.Problems) > 0 {
			return "", false, errors.New(strings.Join(result.Problems, " / "))
		}
		if j.art != nil && (j.scope == match.OnlyCover || j.scope == match.All) {
			var release func()
			ctx, release = match.WithArtLimit(ctx, j.art)
			defer release()
		}
		d, reason := a.online.ResolveBatch(ctx, result.List, j.scope, j.threshold, r, j.emptyOnly)
		if reason != "" {
			if len(result.List) > 0 {
				reason += fmt.Sprintf(" · %d%%", result.List[0].Score.Total)
			}
			return reason, false, nil
		}
		winner := d.Candidate
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		patch = d.ForTrack(j.scope, r, j.emptyOnly)
		note = d.SourceLabel() + "  " + strconv.Itoa(winner.Score.Total) + "%"
		partial = d.Missing(j.scope, r, j.emptyOnly)
		if partial != "" {
			profile = ""
		}
		if len(d.Problems) > 0 {
			note += " · " + strings.Join(d.Problems, " / ")
			if patch.Empty() {
				return note, false, errors.New("来源未能返回所需内容")
			}
		}
	default:
		patch.Tags = media.Tags{}
		for k, values := range j.values {
			if j.emptyOnly && len(r.Tags[k]) > 0 || slices.Equal(r.Tags[k], values) {
				continue
			}
			patch.Tags[k] = values
		}
	}
	if patch.Empty() {
		if partial != "" {
			return note, false, fmt.Errorf("缺少%s，可重试", partial)
		}
		return "无可写差异 " + note, false, a.db.MarkFilled(ctx, r, profile)
	}
	if err = a.db.CheckEcho(ctx, t.ID, t.Path); err != nil {
		return note, false, err
	}
	after, rec, err := media.SaveGuarded(ctx, r, patch, j.backup, func() error { return a.db.CheckEcho(ctx, t.ID, t.Path) })
	if err != nil {
		return note, false, err
	}
	if err = a.db.RecordFill(after, rec, profile); err != nil {
		return note, true, fmt.Errorf("写入成功，但索引更新失败 · %w", err)
	}
	if partial != "" {
		return note, true, fmt.Errorf("已写入可用内容，缺少%s，可重试", partial)
	}
	return note, true, nil
}
