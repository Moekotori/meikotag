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
	"meikotag/internal/organize"
)

type batchPanel struct {
	targets trackSet
	scope   string
	drafts  bool
	form    *batchForm
}
type jobReport struct {
	library.BatchStats
	Issue string
}

func (a *App) beginBatchEdit() {
	if ui.Untrack(a.numChecked) == 0 {
		a.multi.Set(true)
		return
	}
	a.batchEdit()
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
	folders          *media.RhythmFolders
	hideEcho         bool
	skipInstrumental bool
	options          match.Options
	linked           []library.RenamePlan
	renames          map[int64]library.RenamePlan
	output           string
	exportArt        bool
	exportFormat     string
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
	ui.Text("将处理 " + count(p.targets.n) + " 首歌曲").Style(subhead)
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
	skipDone := ui.NewSignal(true)
	if p.drafts {
		ui.Text("只写入各首歌曲的草稿差异。写入失败的草稿将继续保留。").Style(label)
	} else if p.scope != "" {
		// Surface any previously customized settings before a batch starts.
		optionsOpen := ui.NewSignal(a.mode.Peek() == advancedMode || a.parallel.Peek() != defaultParallel ||
			a.threshold.Peek() != match.DefaultThreshold || c.Routes != (match.Routes{}))
		compact := func() bool { return !optionsOpen.Get() }
		panel.Style(s.When(func() bool { return a.c.Size().Get().Height < 680 }, s.MaxHeight(s.Percent(96)), s.Gap(8), s.Padding(14, 23)))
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
			info := "低于最低分或版本有冲突时跳过写入，可在预览或报告中手选。"
			if selected == echoSource {
				options = scopes[:3]
				info = "从关联的 ECHO 曲库读取标签和歌词，保留原曲库。多个来源、路径变动或尚有写入任务时跳过。"
			} else if selected == fileSource {
				options = nil
				info = "导入与歌曲同名的歌词，.tlrc 用作翻译，.rlrc 用作罗马音。保留源文件，同一轨有多份歌词时跳过。"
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
				ui.Row().Hidden(compact).Style(s.Gap(9), s.NoShrink(true)).Children(func() {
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
				ui.Show(optionsOpen.Get, a.thresholdRow, func() {
					ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
						ui.Text(fmt.Sprintf("自动选择来源，匹配度至少 %d%%", a.threshold.Peek())).Style(caption, grow)
						action("chevron-down", "更多匹配选项", ghost, func() { optionsOpen.Set(true) }).
							Style(smallStyle, s.TextColor(blue)).Tooltip("调整各项来源、最低匹配度和同时处理的歌曲数")
					})
				})
			}
			ui.Text(info).Style(s.FontSize(13), s.TextColor(body), s.LineHeight(1.55))
			if selected == webSource {
				ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
					ui.Checkbox(skipDone, "跳过已补全").Tooltip("同一来源和范围，文件未更改时跳过。取消勾选可重新匹配。")
					ui.Spacer()
					ui.Show(optionsOpen.Get, func() {
						ui.Text("同时匹配").Style(caption)
						a.parallelPicker()
					})
				})
			}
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
				a.batch.Set(&batchPanel{targets: p.targets, scope: match.All, form: captureBatch(fields, empty.Peek())})
			}).Style(s.TextColor(blue))
			ui.Spacer()
		} else if p.form != nil {
			action("arrow-left", "返回批量编辑", ghost, func() { a.batch.Set(&batchPanel{targets: p.targets, form: p.form}) }).Style(smallStyle)
			ui.Spacer()
		}
		action("", "取消", button, func() { a.batch.Set(nil) })
		submit := func(preview bool) {
			if !a.canWrite() {
				return
			}
			work := job{hideEcho: a.hideEcho.Peek(), batchPanel: *p, parallel: a.parallel.Peek(), force: !skipDone.Peek(), threshold: a.threshold.Peek(), emptyOnly: empty.Peek(), backup: a.backup.Peek(), values: media.Tags{}}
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
		dialogAction("table-2", "预览差异", func() { submit(true) }, nil)
	})
}
func (a *App) process(ctx context.Context, t media.Summary, j job) (string, bool, error) {
	if j.renames != nil {
		if j.item.HasDraft {
			return "已有未保存的草稿", false, nil
		}
		p, ok := j.renames[t.ID]
		if !ok {
			return "", false, errors.New("缺少重命名预览")
		}
		if err := a.db.Rename(ctx, p); err != nil {
			return "", false, err
		}
		return p.To, true, nil
	}
	if j.output != "" {
		r, err := media.Read(t.Path)
		if err != nil {
			return "", false, err
		}
		names, err := organize.ExportAs(ctx, j.output, r, j.exportFormat, j.exportArt)
		if len(names) == 0 && err == nil {
			return "没有可导出的歌词或封面", false, nil
		}
		return strings.Join(names, "、"), len(names) > 0, err
	}
	r, skipped, err := j.readFile(ctx, t)
	if err != nil || skipped != "" {
		return skipped, false, err
	}
	if j.completes() {
		if err := a.db.CheckCompletion(ctx, t, j.folders); errors.Is(err, media.ErrRhythmGame) {
			return err.Error(), false, nil
		} else if err != nil {
			return "", false, err
		}
	}
	choice, err := a.propose(ctx, r, j)
	if err != nil {
		return choice.note, false, err
	}
	patch, note, partial := choice.patch, choice.note, choice.partial
	profile := choice.profile(j)
	if patch.Empty() && !choice.matched && partial == "" {
		return note, false, nil
	}
	if patch.Empty() {
		if partial != "" {
			return note, false, fmt.Errorf("缺少%s，可重试", partial)
		}
		return "无可写差异 " + note, false, a.db.MarkFilled(ctx, r, profile)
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
	after, rec, err := media.SaveGuarded(ctx, r, patch, j.backup, func() error {
		if j.completes() {
			return a.db.CheckCompletion(ctx, t, nil)
		}
		return a.db.CheckEcho(ctx, t.ID, t.Path)
	})
	if err != nil {
		return note, false, err
	}
	a.notifyEchoSaved(after.Path)
	if err = a.db.RecordFill(after, rec, profile); err != nil {
		return note, true, fmt.Errorf("写入成功，但索引更新失败 · %w", err)
	}
	if partial != "" {
		return note, true, fmt.Errorf("已写入可用内容，缺少%s，可重试", partial)
	}
	return note, true, nil
}

type proposal struct {
	patch                          media.Patch
	note, partial, approvedProfile string
	matched                        bool
}

func (p proposal) profile(j job) string {
	if j.drafts {
		return p.approvedProfile
	}
	if p.matched && p.partial == "" {
		return j.profile()
	}
	return ""
}

func (a *App) batchPatch(ctx context.Context, r media.Record, j job) (media.Patch, string, error) {
	choice, e := a.propose(ctx, r, j)
	if choice.partial != "" {
		choice.note += " · 缺少" + choice.partial
	}
	return choice.patch, choice.note, e
}
func (a *App) propose(ctx context.Context, r media.Record, j job) (proposal, error) {
	if !j.drafts && j.skipInstrumental && match.Instrumental(r.DisplayTitle()) {
		if j.scope == match.OnlyLyrics {
			return proposal{note: "已跳过伴奏歌词"}, nil
		}
		if j.scope == match.All {
			j.scope = match.TagsAndCover
			j.options.Routes.Lyrics = ""
			if j.source == echoSource {
				j.scope = match.OnlyTags
			}
			choice, err := a.requestedPatch(ctx, r, j)
			for k := range choice.patch.Tags {
				if media.IsLyrics(k) {
					delete(choice.patch.Tags, k)
				}
			}
			if choice.note != "" {
				choice.note += "  · "
			}
			choice.note += "已跳过伴奏歌词"
			return choice, err
		}
	}
	return a.requestedPatch(ctx, r, j)
}
func (a *App) requestedPatch(ctx context.Context, r media.Record, j job) (proposal, error) {
	if j.art != nil && (j.scope == match.OnlyCover || j.scope == match.All) {
		var release func()
		ctx, release = match.WithArtLimit(ctx, j.art)
		defer release()
	}
	var err error
	var patch media.Patch
	note, partial := "", ""
	switch {
	case j.drafts:
		pending, ok := j.pending[r.ID]
		if !ok || pending.onDisk {
			pending, err = readDraft(ctx, a.db, r.ID)
			if err != nil {
				return proposal{}, err
			}
		}
		if r.Stamp != pending.stamp || pending.revision != "" && pending.revision != r.Revision {
			return proposal{}, media.ErrChanged
		}
		return proposal{patch: pending.patch, matched: true, approvedProfile: pending.filled}, nil
	case j.source == fileSource || j.source == echoSource:
		patch, note, err = a.offlinePatch(ctx, r, j)
		if err != nil {
			return proposal{}, err
		}
		if patch.Empty() {
			return proposal{note: note + " · 未写入"}, nil
		}
	case j.scope != "":
		if r.Format == media.SACD {
			return proposal{note: "整碟镜像不自动匹配单曲"}, nil
		}
		if j.emptyOnly && match.Covered(j.scope, r) {
			return proposal{note: "已有内容"}, nil
		}
		var fallback media.Tags
		if !j.hideEcho && (r.Title == "" || r.Artist == "") {
			if info := a.db.EchoDetails(ctx, r.ID); len(info) > 0 && info[0].Warning == "" {
				fallback = info[0].Tags
			}
		}
		query := matchQuery(r, fallback)
		if reason := query.ReviewBeforeSearch(j.threshold); reason != "" {
			return proposal{note: reviewPrefix + reason}, nil
		}
		j.scope, j.options = j.options.ForFill(j.scope, r, j.emptyOnly)
		ctx = match.WithOptions(ctx, j.options)
		result := a.online.SearchBatch(ctx, query, j.scope, j.threshold)
		if ctx.Err() != nil {
			return proposal{}, ctx.Err()
		}
		if len(result.List) == 0 && len(result.Problems) > 0 {
			return proposal{}, errors.New(strings.Join(result.Problems, " / "))
		}
		if j.options.Routes != (match.Routes{}) {
			routed, err := a.online.ProposeRouted(ctx, r, result, j.scope, j.options, j.threshold, j.emptyOnly)
			if err == nil && !routed.Approved && routed.Note != "" {
				routed.Note = reviewReason(result, routed.Note)
			}
			return proposal{patch: routed.Patch, note: routed.Note, partial: routed.Missing, matched: routed.Approved}, err
		}
		d, reason := a.online.ResolveBatch(ctx, result.List, j.scope, j.threshold, r, j.emptyOnly)
		if reason != "" {
			return proposal{note: reviewReason(result, reason)}, nil
		}
		winner := d.Candidate
		if ctx.Err() != nil {
			return proposal{}, ctx.Err()
		}
		patch = d.ForTrack(j.scope, r, j.emptyOnly)
		note = d.SourceLabel() + "  " + strconv.Itoa(winner.Score.Total) + "%"
		partial = d.Missing(j.scope, r, j.emptyOnly)

		if len(d.Problems) > 0 {
			note += " · " + strings.Join(d.Problems, " / ")
			if patch.Empty() {
				return proposal{note: note}, errors.New("来源未能返回所需内容")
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
	return proposal{patch: patch, note: note, partial: partial, matched: true}, nil
}

// Shared by preview and direct application. Do all cheap skips before reading
// any audio or talking to a provider. Recheck the metadata on a token miss.
func (j job) readFile(ctx context.Context, t media.Summary) (r media.Record, note string, err error) {
	r, note, err = j.readTrack(ctx, t)
	r.CompactArtwork()
	return
}

func (j job) readTrack(ctx context.Context, t media.Summary) (r media.Record, note string, err error) {
	if t.ID == 0 {
		return r, "已移出曲库", nil
	}
	_, present := j.pending[t.ID]
	present = present || j.item.HasDraft
	if !j.drafts && present {
		return r, "已有未保存的草稿", nil
	}
	if j.drafts && !present {
		return r, "没有草稿", nil
	}
	const unchanged = "已补全 · 文件未变"
	w := j.item
	if w.Revision != "" && w.Size == t.Size && w.Modified == t.Modified && media.SameToken(t.Path, w.Token) {
		return r, unchanged, nil
	}
	if j.reads != nil {
		select {
		case j.reads <- struct{}{}:
			defer func() { <-j.reads }()
		case <-ctx.Done():
			return r, "", ctx.Err()
		}
	}
	if err = ctx.Err(); err != nil {
		return r, "", err
	}
	r, err = media.Read(t.Path)
	if err != nil {
		return media.Record{}, "", err
	}
	r.ID = t.ID
	if w.Revision != "" && w.Revision == r.Revision && w.Size == r.Size && w.Modified == r.Modified {
		return media.Record{}, unchanged, nil
	}
	if t.Modified >= 0 && r.Stamp != t.Stamp && !present {
		return media.Record{}, "", media.ErrChanged
	}
	return r, "", ctx.Err()
}
