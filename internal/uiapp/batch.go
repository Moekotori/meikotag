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
	targets      trackSet
	scope        string
	drafts       bool
	form         *batchForm
	confirmation *draftConfirmation
}
type jobReport struct {
	library.BatchStats
	Issue string
	next  *planOptions // Untouched preview pages, only for this open report.
}

func (a *App) beginBatchEdit() {
	if ui.Untrack(a.numChecked) == 0 {
		a.multi.Set(true)
		a.openResults()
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

type job struct {
	folders          *media.RhythmFolders
	guardCompletion  bool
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
	return j.guardCompletion || !j.drafts && (j.scope != "" || j.source == echoSource || j.source == fileSource)
}

func (a *App) batchDialog(p *batchPanel, panel ui.Element) {
	panel.Style(s.Width(550), s.MaxHeight(s.Percent(90)), s.Gap(16), s.Padding(23), s.Radius(17), enter)
	if p.drafts {
		a.draftDialog(p, panel)
		return
	}
	heading := "批量编辑"
	if p.scope != "" {
		heading = "批量补全"
	}
	dialogTitle("sliders-horizontal", heading, func() { a.batch.Set(nil) })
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
	if p.scope != "" {
		ui.Text("已选 " + count(p.targets.n) + " 首").Style(subhead)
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
			info := "匹配度不足或版本冲突时，可在预览中手选。"
			if selected == echoSource {
				options = scopes[:3]
				info = "从关联的 ECHO 曲库读取标签和歌词。"
			} else if selected == fileSource {
				options = nil
				info = "按文件名配对歌词，.tlrc 为翻译，.rlrc 为罗马音。"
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
			ui.Text(info).Style(caption)
			if selected == webSource {
				ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
					ui.Checkbox(skipDone, "跳过已补全").Tooltip("取消勾选会重新匹配。勾选「只填入空字段」时仍保留已有内容。")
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
	ui.Row().Style(s.Gap(14), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return !empty.Get() }, func() {
			ui.Text("允许覆盖已有内容").Style(caption, s.TextColor(amber))
		})
		a.backupNote()
	})
	ui.Row().Style(s.Gap(9), s.Justify(s.End)).Children(func() {
		if p.scope == "" {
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
			if work.scope == "" && len(work.values) == 0 {
				a.c.Toast("请填写需要修改的字段")
				return
			}

			a.batch.Set(nil)
			if preview {
				if p.scope == "" {
					work.form = captureBatch(fields, empty.Peek())
				}
				a.previewBatch(work)
			} else {
				a.runJob(work)
			}
		}
		disabled := ui.NewMemo(func() bool {
			if a.scanning.Get() || a.writing.Get() {
				return true
			}
			if p.scope != "" {
				return false
			}
			for _, v := range fields {
				if strings.TrimSpace(v.Get()) != "" {
					return false
				}
			}
			return true
		}).Get
		action("save-all", "确认写入", button, func() { submit(false) }).Disabled(disabled).Tooltip("直接写入上面指定的内容")
		dialogAction("table-2", "预览差异", func() { submit(true) }, disabled)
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
	r, skipped, err := a.readFile(ctx, t, j)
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
	ctx, release := j.limitArtwork(ctx)
	defer release()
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
			if err := a.db.CheckCompletion(ctx, t, nil); err != nil {
				return err
			}
		} else if err := a.db.CheckEcho(ctx, t.ID, t.Path); err != nil {
			return err
		}
		if j.item.Started != 0 {
			return a.db.CheckWork(ctx, j.item)
		}
		return a.db.CheckEdit(ctx, t.ID, j.item.Edit)
	})
	if err != nil {
		return note, false, err
	}
	a.notifyEchoSaved(after.Path, rec.Before, rec.After, r.Tags.First("BPM") != after.Tags.First("BPM"))
	if err = a.db.RecordBatchFill(after, rec, profile, j.item, partial != ""); err != nil {
		if errors.Is(err, library.ErrRepairUnrecorded) {
			return library.IndexRescanPrefix + err.Error(), true, nil
		}
		return library.IndexRepairPrefix + err.Error(), true, nil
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

// Keep the permit until the write has released the downloaded artwork.
// The matcher acquires it lazily, only if a cover is actually requested.
func (j job) limitArtwork(ctx context.Context) (context.Context, func()) {
	if j.art == nil || j.drafts || j.source != webSource {
		return ctx, func() {}
	}
	return match.WithArtLimit(ctx, j.art)
}

func (a *App) requestedPatch(ctx context.Context, r media.Record, j job) (proposal, error) {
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
		// Force a fresh search, but still protect populated fields when applying it.
		if !j.force && j.emptyOnly && match.Covered(j.scope, r) {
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
func (a *App) readFile(ctx context.Context, t media.Summary, j job) (r media.Record, note string, err error) {
	r, note, err = a.readTrack(ctx, t, j)
	r.CompactArtwork()
	return
}

func (a *App) readTrack(ctx context.Context, t media.Summary, j job) (r media.Record, note string, err error) {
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
	useCompletion := !j.force && w.Revision != ""
	if useCompletion && w.Size == t.Size && w.Modified == t.Modified && media.SameToken(t.Path, w.Token) {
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
	const replaced = "文件或独立标签已更换，请重新核对"
	if w.Started != 0 && r.CompanionKey != w.CompanionKey {
		return media.Record{}, replaced, nil
	}
	if w.FileKey != "" && r.FileKey != w.FileKey {
		// Only a new, explicit rematch can reconcile an old staged key.
		// A paused selection must retain the identity it was approved for.
		if !j.force || !j.networkMatch() || j.previous.Started != 0 || r.Stamp != t.Stamp {
			return media.Record{}, replaced, nil
		}
		ok, e := a.db.RepairBatchFileKey(ctx, w, r)
		if e != nil {
			return media.Record{}, "", e
		}
		if !ok {
			return media.Record{}, replaced, nil
		}
	}
	if useCompletion && w.Revision == r.Revision && w.Size == r.Size && w.Modified == r.Modified {
		return media.Record{}, unchanged, nil
	}
	if t.Modified >= 0 && r.Stamp != t.Stamp && !present {
		return media.Record{}, "", media.ErrChanged
	}
	return r, "", ctx.Err()
}
