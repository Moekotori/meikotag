package uiapp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type batchPanel struct {
	ids    []int64
	scope  string
	drafts bool
}
type jobReport struct {
	library.BatchStats
	Issue string
}

func (a *App) batchEdit() {
	ids := a.selectedIDs()
	if len(ids) > 0 {
		a.batch.Set(&batchPanel{ids: ids})
	}
}
func (a *App) batchMatch(scope string) {
	ids := a.selectedIDs()
	if len(ids) > 0 {
		a.batch.Set(&batchPanel{ids: ids, scope: scope})
	}
}
func (a *App) saveAll() {
	if len(a.drafts) == 0 || !a.canWrite() {
		return
	}
	ids := a.dirty.PeekKeys()
	slices.Sort(ids)
	a.batch.Set(&batchPanel{ids: ids, drafts: true})
}

type job struct {
	batchPanel
	source            string
	threshold         int
	emptyOnly, backup bool
	values            media.Tags
	pending           map[int64]draft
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
	ui.Text("将处理 " + count(len(p.ids)) + " 首歌曲").Style(subhead)
	fields := map[string]*ui.Signal[string]{}
	scope := ui.NewSignal(p.scope)
	source := ui.NewSignal(webSource)
	empty := ui.NewSignal(a.emptyOnly.Peek())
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
			action("cloud-download", "批量补全…", ghost, func() { a.batch.Set(&batchPanel{ids: p.ids, scope: match.All}) }).Style(s.TextColor(blue))
			ui.Spacer()
		}
		action("", "取消", button, func() { a.batch.Set(nil) })
		action("save-all", "确认写入", primary, func() {
			if !a.canWrite() {
				return
			}
			work := job{batchPanel: *p, threshold: a.threshold.Peek(), emptyOnly: empty.Peek(), backup: a.backup.Peek(), values: media.Tags{}, pending: map[int64]draft{}}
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
			for id, d := range a.drafts {
				d.patch.Tags = d.patch.Tags.Copy()
				work.pending[id] = d
			}
			a.batch.Set(nil)
			a.runJob(work)
		})
	})
}
func (a *App) runJob(work job) {
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("准备写入…")
	a.player.reset()
	go func() {
		defer cancel()
		report := jobReport{BatchStats: library.BatchStats{Started: time.Now().UnixNano(), Total: len(work.ids)}}
		var saved []int64
		last := time.Time{}
		items := make([]library.Outcome, 0, 128)
		flush := func() bool {
			err := a.db.SaveOutcomes(a.ctx, report.BatchStats, items)
			items = items[:0]
			if err != nil {
				report.Issue = "结果未能完整记录，已停止后续处理 · " + err.Error()
				return false
			}
			return true
		}
		for _, id := range work.ids {
			if ctx.Err() != nil {
				break
			}
			t, err := a.db.Track(id)
			var result string
			var wrote bool
			if err == nil {
				result, wrote, err = a.process(ctx, t, work)
			}
			if errors.Is(err, context.Canceled) {
				break
			}
			if wrote && work.drafts {
				saved = append(saved, id)
			}
			item := library.Outcome{ID: id, Note: result}
			switch {
			case err != nil:
				report.Failed++
				item.State = library.Failed
				item.Note = err.Error()
				if result != "" {
					item.Note = result + " · " + item.Note
				}
			case !wrote:
				report.Skipped++
				item.State = library.Skipped
			default:
				report.Written++
				item.State = library.Written
			}
			report.Done++
			items = append(items, item)
			if len(items) == cap(items) && !flush() {
				break
			}
			if time.Since(last) > 160*time.Millisecond {
				last = time.Now()
				status := fmt.Sprintf("正在处理 %s / %s  ·  已写入 %s 首", count(report.Done), count(report.Total), count(report.Written))
				a.c.Post(func() { a.status.Set(status) })
			}
		}
		if len(items) > 0 {
			flush()
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			for _, id := range saved {
				delete(a.drafts, id)
				a.dirty.Delete(id)
			}
			a.clearChecks()
			if a.active.Peek() != 0 {
				a.load(a.active.Peek())
			}
			a.refresh(0, false)
			a.report.Set(&report)
		})
	}()
}
func (a *App) process(ctx context.Context, t media.Summary, j job) (string, bool, error) {
	pending, ok := j.pending[t.ID]
	if !j.drafts && ok {
		return "已有未保存的草稿", false, nil
	}
	if j.drafts && !ok {
		return "没有草稿", false, nil
	}
	r, err := media.Read(t.Path)
	if err != nil {
		return "", false, err
	}
	r.ID = t.ID
	if t.Modified >= 0 && r.Stamp != t.Stamp && !ok {
		return "", false, media.ErrChanged
	}
	var patch media.Patch
	note := ""
	switch {
	case j.drafts:
		if r.Stamp != pending.stamp {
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
		if j.emptyOnly && (j.scope == match.OnlyLyrics && r.HasLyrics || j.scope == match.OnlyCover && r.HasCover) {
			return "已有内容", false, nil
		}
		var fallback media.Tags
		if r.Title == "" || r.Artist == "" {
			if info := a.db.EchoDetails(ctx, t.ID); len(info) > 0 && info[0].Warning == "" {
				fallback = info[0].Tags
			}
		}
		result := a.online.Search(ctx, matchQuery(r, fallback), j.scope, nil)
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		if len(result.List) == 0 && len(result.Problems) > 0 {
			return "", false, errors.New(strings.Join(result.Problems, " / "))
		}
		winner, reason := match.Automatic(result.List, j.threshold, j.scope == match.OnlyLyrics)
		if reason != "" {
			if len(result.List) > 0 {
				reason += fmt.Sprintf(" · %d%%", result.List[0].Score.Total)
			}
			return reason, false, nil
		}
		d := a.online.Resolve(ctx, winner, j.scope)
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		patch = d.ForTrack(j.scope, r, j.emptyOnly)
		note = winner.Source + "  " + strconv.Itoa(winner.Score.Total) + "%"
		if len(d.Problems) > 0 {
			note += " · " + strings.Join(d.Problems, " / ")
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
		return "无可写差异 " + note, false, nil
	}
	if err = a.db.CheckEcho(ctx, t.ID, t.Path); err != nil {
		return note, false, err
	}
	after, rec, err := media.Save(ctx, r, patch, j.backup)
	if err != nil {
		return note, false, err
	}
	if err = a.db.RecordSave(after.Summary, rec); err != nil {
		return note, true, fmt.Errorf("写入成功，但索引更新失败 · %w", err)
	}
	return note, true, nil
}
