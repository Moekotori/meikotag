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
	"meikotag/internal/organize"
)

type batchPanel struct {
	ids    []int64
	scope  string
	drafts bool
	form   *batchForm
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
	folders          *media.RhythmFolders
	hideEcho         bool
	skipInstrumental bool
	options          match.Options
	renames          []library.RenamePlan
	output           string
	exportArt        bool
	exportFormat     string
	batchPanel
	source            string
	threshold         int
	emptyOnly, backup bool
	values            media.Tags
	pending           map[int64]draft
}

func (j job) completes() bool {
	return !j.drafts && (j.scope != "" || j.source == echoSource || j.source == fileSource)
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
	c := &a.choices
	startScope, startSource := p.scope, webSource
	onlyEmpty := &c.EditEmpty
	if p.scope != "" {
		onlyEmpty = &c.BatchEmpty
		if p.scope == match.All {
			startScope, startSource = c.BatchScope, c.BatchSource
			if startSource == echoSource && (a.hideEcho.Peek() || startScope == match.OnlyCover) {
				startSource = webSource
			}
			if startSource == fileSource {
				startScope = match.OnlyLyrics
			}
		}
	}
	scope, source := ui.NewSignal(startScope), ui.NewSignal(startSource)
	empty := ui.NewSignal(a.emptyOnly.Peek())
	if *onlyEmpty != nil {
		empty.Set(**onlyEmpty)
	}
	if p.form != nil && p.scope == "" {
		empty.Set(p.form.empty)
	}
	emptyDefault := empty.Peek()
	ui.Watch(empty.Get, func(value, _ bool) {
		if value != emptyDefault {
			*onlyEmpty = &value
			emptyDefault = value
			a.savePrefsSoon()
		}
	})
	skipInst := choice(a, &a.work.config.SkipInstrumental)
	route := map[string]*ui.Signal[string]{match.OnlyTags: choice(a, &c.Routes.Tags), match.OnlyLyrics: ui.NewSignal(c.Routes.Lyrics), match.OnlyCover: choice(a, &c.Routes.Cover)}
	if !a.amll.Peek() && c.Routes.Lyrics == match.ITunes {
		route[match.OnlyLyrics].Set("")
	}
	remember(a, route[match.OnlyLyrics], &c.Routes.Lyrics)
	if p.drafts {
		ui.Text("只写入各首歌曲的草稿差异。写入失败的草稿将继续保留。").Style(label)
	} else if p.scope != "" {
		remember(a, source, &c.BatchSource)
		remember(a, scope, &c.BatchScope)
		ui.Row().Style(s.Gap(7)).Children(func() {
			ui.Text("来源").Style(label, s.Width(46))
			for _, opt := range []scopeChoice{{webSource, "联网匹配"}, {echoSource, "ECHO 曲库"}, {fileSource, "同名歌词"}} {
				if opt.id == echoSource && a.hideEcho.Peek() {
					continue
				}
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
			if selected == webSource {
				ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
					for _, choice := range scopes[1:] {
						k := choice.id
						ui.Show(func() bool { return scope.Get() == match.All || scope.Get() == k }, func() {
							sources := []string{"", match.NetEase, match.QQ, match.MusicBrainz, match.ITunes}
							if k == match.OnlyLyrics {
								sources = []string{"", match.NetEase, match.QQ, match.LRCLib}
								if a.amll.Peek() {
									sources = append(sources, match.ITunes)
								}
							}
							ui.Column().Style(grow, s.Gap(5)).Children(func() {
								name := strings.TrimPrefix(choice.name, "仅")
								ui.Text(name + "来源").Style(caption)
								ui.SelectNamed(route[k], sources, func(v string) string { return first(v, "自动") }).Style(s.Width(s.Fill))
							})
						})
					}
				})
			}
			ui.Text(info).Style(s.FontSize(13), s.TextColor(body), s.LineHeight(1.55))
		})
		ui.Row().Style(s.Gap(24)).Children(func() {
			ui.Checkbox(empty, "只填入空字段")
			ui.Show(func() bool { return scope.Get() == match.All || scope.Get() == match.OnlyLyrics }, func() {
				ui.Checkbox(skipInst, "跳过伴奏歌词").Tooltip("按曲名识别伴奏、Instrumental、Off Vocal 等版本，仍可补标签和封面")
			})
		})
	} else {
		a.commonFields(p, panel, fields, empty)
	}
	ui.Box().Style(rule)
	note := "预览不改文件。「确认写入」会保留上一版备份。"
	if !a.backup.Peek() {
		note = "预览不改文件。已关闭备份，写入后无法恢复上一版。"
	}
	if !p.drafts {
		note += "跳过已有草稿的歌曲。"
	}
	if p.scope != "" {
		note += "自动跳过音游文件夹。"
	}
	ui.Text(note).Style(s.FontSize(13), s.TextColor(amber), s.LineHeight(1.55))
	ui.Row().Style(s.Gap(9), s.Justify(s.End)).Children(func() {
		if p.scope == "" && !p.drafts {
			action("cloud-download", "批量补全…", ghost, func() {
				a.batch.Set(&batchPanel{ids: p.ids, scope: match.All, form: captureBatch(fields, empty.Peek())})
			}).Style(s.TextColor(blue))
			ui.Spacer()
		} else if p.form != nil {
			action("arrow-left", "返回批量编辑", ghost, func() { a.batch.Set(&batchPanel{ids: p.ids, form: p.form}) }).Style(smallStyle)
			ui.Spacer()
		}
		action("", "取消", button, func() { a.batch.Set(nil) })
		submit := func(preview bool) {
			if !a.canWrite() {
				return
			}
			work := job{hideEcho: a.hideEcho.Peek(), batchPanel: *p, threshold: a.threshold.Peek(), emptyOnly: empty.Peek(), backup: a.backup.Peek(), values: media.Tags{}, pending: map[int64]draft{}}
			work.scope = scope.Peek()
			if work.scope == match.All || work.scope == match.OnlyLyrics {
				work.skipInstrumental = skipInst.Peek()
			}
			work.options = a.onlineOptions()
			selectedSource := func(k string) string {
				if work.scope == match.All || work.scope == k {
					return route[k].Peek()
				}
				return ""
			}
			work.options.Routes = match.Routes{Tags: selectedSource(match.OnlyTags), Lyrics: selectedSource(match.OnlyLyrics), Cover: selectedSource(match.OnlyCover)}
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
				// History publishes immutable drafts. Share their string
				// slices and image data with this job's own map.
				work.pending[id] = d
			}
			a.batch.Set(nil)
			if preview {
				if p.scope == "" && !p.drafts {
					work.form = captureBatch(fields, empty.Peek())
				}
				a.previewBatch(work)
			} else {
				a.runJob(work)
			}
		}
		action("save-all", "确认写入", button, func() { submit(false) }).Tooltip("直接写入上面指定的内容")
		action("table-2", "预览差异", primary, func() { submit(true) })
	})
}
func (a *App) runJob(work job) {
	if work.completes() {
		work.folders = &media.RhythmFolders{}
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = func() {
		cancel()
		a.status.Set("正在停止，等待当前文件处理完毕…")
	}
	a.writing.Set(true)
	phase := "正在处理"
	if len(work.renames) > 0 {
		a.status.Set("正在核对并重命名音频、外置歌词和播放列表…")
	} else if work.networkMatch() {
		phase = "联网匹配"
		a.status.Set("联网匹配 0 / " + count(len(work.ids)))
	} else if work.output != "" {
		phase = "正在导出"
		a.status.Set("准备导出…")
	} else {
		a.status.Set("准备写入…")
	}
	a.player.reset()
	go func() {
		defer cancel()
		report := jobReport{BatchStats: library.BatchStats{Started: time.Now().UnixNano(), Total: len(work.ids)}}
		var saved []int64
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
		type outcome struct {
			note  string
			wrote bool
			err   error
		}
		collect := func(i int, r outcome) bool {
			id := work.ids[i]
			result, wrote, err := r.note, r.wrote, r.err
			if !wrote && len(work.renames) == 0 && errors.Is(err, context.Canceled) {
				return false
			}
			if wrote && work.output == "" {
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
			if report.Issue == "" {
				items = append(items, item)
				if len(items) == cap(items) && !flush() {
					return false
				}
			}
			return report.Issue == ""
		}
		if len(work.renames) > 0 {
			err := a.db.RenameBatch(ctx, work.renames)
			// The transaction is already complete. Even a late cancel must
			// not leave committed files out of history or the report.
			for i, p := range work.renames {
				var note string
				if err == nil {
					note = fmt.Sprintf("%s · 外置歌词 %d 份 · 播放列表 %d 份", p.To, len(p.Lyrics), len(p.Playlists))
					if p.Warning != "" {
						note += " · " + p.Warning
					}
				}
				collect(i, outcome{note, err == nil, err})
			}
		} else {
			progress := a.trackProgress(ctx, phase, len(work.ids), work.output == "")
			runTracks(ctx, len(work.ids), work.workers(), func(ctx context.Context, i int) outcome {
				t, err := a.db.Track(work.ids[i])
				if err != nil {
					progress(false)
					return outcome{err: err}
				}
				note, wrote, err := a.process(ctx, t, work)
				progress(wrote && err == nil)
				return outcome{note, wrote, err}
			}, collect)
		}
		if len(items) > 0 && report.Issue == "" {
			flush()
		}
		a.c.Post(func() {
			a.jobCancel = nil
			a.writing.Set(false)
			a.status.Set("")
			a.forgetHistory(saved)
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
	if j.output != "" {
		r, err := media.Read(t.Path)
		if err != nil {
			return "", false, err
		}
		names, err := organize.ExportAs(ctx, j.output, r, j.exportFormat, j.exportArt)
		if len(names) == 0 && err == nil {
			return "没有可导出的内嵌内容", false, nil
		}
		return strings.Join(names, "、"), len(names) > 0, err
	}
	_, ok := j.pending[t.ID]
	if !j.drafts && ok {
		return "已有未保存的草稿", false, nil
	}
	if j.drafts && !ok {
		return "没有草稿", false, nil
	}
	if j.completes() {
		if err := a.db.CheckCompletion(ctx, t, j.folders); errors.Is(err, media.ErrRhythmGame) {
			return err.Error(), false, nil
		} else if err != nil {
			return "", false, err
		}
	}
	r, err := media.Read(t.Path)
	if err != nil {
		return "", false, err
	}
	r.ID = t.ID
	if t.Modified >= 0 && r.Stamp != t.Stamp && !ok {
		return "", false, media.ErrChanged
	}
	patch, note, err := a.batchPatch(ctx, r, j)
	if err != nil {
		return note, false, err
	}
	if patch.Empty() {
		return "无可写差异 " + note, false, nil
	}
	if j.completes() {
		err = a.db.CheckCompletion(ctx, t, j.folders)
		if errors.Is(err, media.ErrRhythmGame) {
			return err.Error(), false, nil
		}
	} else {
		err = a.db.CheckEcho(ctx, t.ID, t.Path)
	}
	if err != nil {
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
func (a *App) batchPatch(ctx context.Context, r media.Record, j job) (media.Patch, string, error) {
	if !j.drafts && j.skipInstrumental && match.Instrumental(r.DisplayTitle()) {
		if j.scope == match.OnlyLyrics {
			return media.Patch{}, "已跳过伴奏歌词", nil
		}
		if j.scope == match.All {
			j.scope = match.TagsAndCover
			j.options.Routes.Lyrics = ""
			if j.source == echoSource {
				j.scope = match.OnlyTags
			}
			patch, note, err := a.requestedPatch(ctx, r, j)
			for k := range patch.Tags {
				if media.IsLyrics(k) {
					delete(patch.Tags, k)
				}
			}
			if note != "" {
				note += "  · "
			}
			return patch, note + "已跳过伴奏歌词", err
		}
	}
	return a.requestedPatch(ctx, r, j)
}
func (a *App) requestedPatch(ctx context.Context, r media.Record, j job) (media.Patch, string, error) {
	var patch media.Patch
	note := ""
	var err error
	switch {
	case j.drafts:
		pending := j.pending[r.ID]
		if r.Stamp != pending.stamp {
			return patch, "", media.ErrChanged
		}
		patch = pending.patch
	case j.source == fileSource || j.source == echoSource:
		patch, note, err = a.offlinePatch(ctx, r, j)
		if err != nil {
			return patch, "", err
		}
		if patch.Empty() {
			return patch, note + " · 未写入", nil
		}
	case j.scope != "":
		if j.emptyOnly && (j.scope == match.OnlyLyrics && r.HasLyrics || j.scope == match.OnlyCover && r.HasCover) {
			return patch, "已有内容", nil
		}
		var fallback media.Tags
		if !j.hideEcho && (r.Title == "" || r.Artist == "") {
			if info := a.db.EchoDetails(ctx, r.ID); len(info) > 0 && info[0].Warning == "" {
				fallback = info[0].Tags
			}
		}
		result := a.online.SearchWith(ctx, matchQuery(r, fallback), j.scope, j.options, nil, nil)
		if ctx.Err() != nil {
			return patch, "", ctx.Err()
		}
		if len(result.List) == 0 && len(result.Problems) > 0 {
			return patch, "", errors.New(strings.Join(result.Problems, " / "))
		}
		if j.options.Routes != (match.Routes{}) {
			return a.online.RoutedPatch(ctx, r, result, j.scope, j.options, j.threshold, j.emptyOnly)
		}
		winner, reason := match.Automatic(result.List, j.threshold, j.scope == match.OnlyLyrics)
		if reason != "" {
			if len(result.List) > 0 {
				reason += fmt.Sprintf(" · %d%%", result.List[0].Score.Total)
			}
			return patch, reason, nil
		}
		j.options.SkipCover = j.emptyOnly && r.HasCover
		d := a.online.ResolveWith(ctx, winner, j.scope, j.options)
		if ctx.Err() != nil {
			return patch, "", ctx.Err()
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

	return patch, note, nil
}
