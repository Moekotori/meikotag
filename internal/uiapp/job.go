package uiapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

const (
	defaultParallel = 12
	maxParallel     = 16
)

// Store only the user's batch choices. Credentials, fetched results, audio
// and artwork never enter the queue. A restart always requires confirmation.
type jobOptions struct {
	GuardCompletion               bool `json:",omitempty"`
	Source, Scope                 string
	Threshold                     int
	Drafts, Empty, Backup         bool
	Values                        media.Tags
	Search                        match.Options
	Output                        string
	ExportArt, ExportWords, Force bool
	Renames                       map[int64]library.RenamePlan
	ExportFormat                  string
	SkipInstrumental              bool
}

func (j job) encodeOptions() string {
	b, _ := json.Marshal(jobOptions{
		GuardCompletion: j.guardCompletion,
		Source:          j.source, Scope: j.scope, Threshold: j.threshold,
		Drafts: j.drafts, Empty: j.emptyOnly, Backup: j.backup, Force: j.force,
		Values: j.values, Search: j.options, Output: j.output,
		ExportArt: j.exportArt, ExportWords: j.exportFormat != "", ExportFormat: j.exportFormat,
		Renames: j.renames, SkipInstrumental: j.skipInstrumental,
	})
	return string(b)
}

// Restore the approved choices, keeping a backup if either configuration
// requires one. Older reports only stored the ExportWords switch.
func (opt jobOptions) resume(previous library.BatchStats, retry, backup, hideEcho bool, parallel int) job {
	if opt.ExportWords && opt.ExportFormat == "" {
		opt.ExportFormat = "原文"
	}
	return job{
		guardCompletion: opt.GuardCompletion,
		batchPanel:      batchPanel{scope: opt.Scope, drafts: opt.Drafts},
		source:          opt.Source, threshold: match.Threshold(opt.Threshold),
		emptyOnly: opt.Empty, backup: opt.Backup || backup, force: opt.Force,
		values: opt.Values, options: opt.Search, output: opt.Output,
		exportArt: opt.ExportArt, exportFormat: opt.ExportFormat, renames: opt.Renames,
		skipInstrumental: opt.SkipInstrumental, hideEcho: hideEcho, parallel: parallel,
		previous: previous, retry: retry,
	}
}

func (j job) profile() string {
	if j.source != webSource || j.scope == "" {
		return ""
	}
	// Version 1 did not record the acceptance threshold. An old result
	// cannot establish that this song passed the user's current minimum.
	profile := "web/2/" + j.scope + "/" + strconv.FormatBool(j.emptyOnly) + "/" + strconv.Itoa(match.Threshold(j.threshold))
	if j.hideEcho {
		profile += "/no-echo"
	}
	if j.skipInstrumental {
		profile += "/skip-instrumental"
	}
	if j.options != (match.Options{}) {
		b, _ := json.Marshal(j.options)
		profile += "/" + string(b)
	}
	return profile
}
func (j job) concurrency() int {
	if j.output != "" || len(j.renames) != 0 {
		return 1
	}
	if j.networkMatch() {
		if j.parallel == 0 {
			return defaultParallel
		}
		return min(maxParallel, max(1, j.parallel))
	}
	return media.MaxFileWrites
}
func (a *App) resumeJob(r *jobReport, retry bool) {
	if !a.canWrite() {
		return
	}
	var opt jobOptions
	if json.Unmarshal([]byte(r.Options), &opt) != nil {
		a.c.Toast("此报告缺少批量选项，请重新选择曲目")
		return
	}
	opt.Threshold = match.Threshold(opt.Threshold)
	if opt.Source == echoSource && a.hideEcho.Peek() {
		a.c.Toast("已关闭 ECHO 补全")
		return
	}
	n, title := r.Total-r.Done, "继续未完成项"
	if retry {
		n, title = r.Failed, "重试失败项"
	}
	if n <= 0 {
		return
	}
	desc := "批量标签"
	if opt.Drafts {
		desc = "上次确认且未变化的草稿"
	}
	for _, s := range scopes {
		if s.id == opt.Scope {
			desc = map[string]string{webSource: "联网匹配", fileSource: "同名歌词", echoSource: "ECHO 曲库"}[opt.Source] + " · " + s.name
			if opt.Source == webSource {
				desc += fmt.Sprintf(" · 至少 %d%%", opt.Threshold)
			}
		}
	}
	if !opt.Drafts && opt.Output == "" && opt.Renames == nil {
		if opt.Empty {
			desc += " · 仅空字段"
		} else {
			desc += " · 可替换已有内容"
		}
	}
	if opt.Backup || a.backup.Peek() {
		desc += " · 保留备份"
	} else {
		desc += " · 不保留备份"
	}
	if opt.Output != "" {
		desc = "导出到 " + opt.Output
	}
	if opt.Renames != nil {
		desc = "按上次预览继续重命名，逐个核对原文件和目标路径"
	}
	a.ask(fmt.Sprintf("%s · %s 首", title, count(n)), desc+"。已成功写入的曲目不会重复处理。", title, func() {
		if !a.canWrite() {
			return
		}
		a.report.Set(nil)
		a.runJobThen(opt.resume(r.BatchStats, retry, a.backup.Peek(), a.hideEcho.Peek(), a.parallel.Peek()), r.next)
	})
}

func (a *App) runJob(work job) {
	a.runJobThen(work, nil)
}

func (a *App) runJobThen(work job, next *planOptions) {
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = func() { cancel(); a.status.Set("正在停止，等待当前文件处理完毕…") }
	a.writing.Set(true)
	if work.source == webSource && work.scope != "" {
		a.status.Set(fmt.Sprintf("正在匹配  ·  并发 %d  ·  等待首批结果…", work.concurrency()))
	} else {
		a.status.Set("正在准备批量任务…")
	}
	a.player.reset()
	// The journal is flushed before the worker starts. Only load drafts
	// belonging to the current page from SQLite, never clone the library.
	go func() {
		defer cancel()
		// Store a sparse bitmap of successful files, not a growing list of
		// every ID. Only drafts and undo entries need to be visited on the UI thread.
		saved := selection{blocks: make(map[int64]*selectionBlock)}
		if err := a.journal.flush(); err != nil {
			a.c.Post(func() {
				a.jobCancel = nil
				a.writing.Set(false)
				a.status.Set("")
				if work.drafts && len(work.pending) != 0 {
					a.refreshDrafts(work.pending)
				}
				a.notice(err)
			})
			return
		}
		report := a.execute(ctx, work, func(status string) { a.c.Post(func() { a.status.Set(status) }) }, saved.recordID)
		a.c.Post(func() {
			a.jobCancel = nil
			a.writing.Set(false)
			a.status.Set("")
			if len(saved.blocks) > 0 {
				a.pruneSaved(&saved)
				if work.drafts {
					a.draftSeq++
					for id := range a.drafts {
						if saved.PeekHas(id) {
							a.replaceDraft(id, draft{})
						}
					}
				}
			}
			if report.Started == 0 {
				if work.drafts && len(work.pending) != 0 {
					a.refreshDrafts(work.pending)
				}
				if report.Issue != "" {
					a.c.Toast(report.Issue)
				} else {
					a.c.Toast("任务准备已取消，未写入文件")
				}
				return
			}
			a.clearChecks()
			if a.active.Peek() != 0 {
				a.load(a.active.Peek())
			}
			a.refresh(0, false)
			a.repairCount = max(a.repairCount, report.ToRepair)
			if report.Issue == "" && report.ToRepair == 0 && report.Total > 0 && report.Written == report.Total && report.Done == report.Total &&
				work.output == "" && len(work.linked) == 0 && work.renames == nil && work.previous.Started == 0 {
				if next != nil {
					a.c.Toast("本批已保存 " + count(report.Written) + " 首")
					a.preparePlan(*next)
				} else {
					a.c.ToastAction("已保存 "+count(report.Written)+" 首", "查看报告", func() { a.openReport(report.Started) })
				}
				return
			}
			report.next = next
			a.report.Set(&report)
		})
	}()
}

type task struct {
	item  library.WorkItem
	track media.Summary
}
type completed struct {
	result library.QueueResult
	wrote  bool
}

func (a *App) execute(parent context.Context, j job, progress func(string), saved func(int64)) jobReport {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if len(j.linked) > 0 {
		return a.renameSelection(ctx, j.linked, saved)
	}
	if j.completes() {
		j.folders = &media.RhythmFolders{}
	}
	b := j.previous
	if b.Started == 0 {
		var err error
		b, err = a.db.PrepareBatch(ctx, j.targets.n, j.targets.ids, j.encodeOptions())
		if err != nil {
			if ctx.Err() != nil {
				return jobReport{}
			}
			return jobReport{Issue: "无法准备批量任务 · " + err.Error()}
		}
	}
	report := jobReport{BatchStats: b}
	state := library.AnyState
	if j.retry {
		state = library.Failed
	}
	workers := min(j.concurrency(), max(1, b.Total))
	if workers > 1 && j.source == webSource {
		ctx = match.BatchContext(ctx)
	}
	j.reads = make(chan struct{}, min(workers, media.MaxFileWrites))
	j.art = make(chan struct{}, 2)
	tasks := make(chan task, workers)
	results := make(chan completed, workers)
	feedErr := make(chan error, 1)
	profile := j.profile()
	if j.force {
		profile = ""
	}
	go func() { defer close(tasks); feedErr <- a.feed(ctx, b.Started, state, profile, tasks) }()
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			local, closeDB := library.EchoSession(ctx)
			defer closeDB()
			work := j
			for item := range tasks {
				if ctx.Err() != nil {
					return
				}
				work.item = item.item
				result := a.doTask(local, item, work)
				// A cancel may race with a successful rename. Drain committed writes
				// even when the caller has already stopped sending work.
				if ctx.Err() != nil && !result.wrote {
					return
				}
				results <- result
			}
		})
	}
	go func() { group.Wait(); close(results) }()
	pending := make([]library.QueueResult, 0, 128)
	last := time.Time{}
	committed := time.Now()
	start := committed
	processed, rescan := 0, 0
	flush := func() {
		if len(pending) == 0 || report.Issue != "" {
			return
		}
		if err := a.db.Checkpoint(a.ctx, report.BatchStats, state, pending); err != nil {
			report.Issue = "记录进度失败，已停止后续处理 · " + err.Error()
			cancel()
		}
		pending = pending[:0]
		committed = time.Now()
	}
	for c := range results {
		processed++
		if c.wrote && j.output == "" {
			saved(c.result.ID)
		}
		if j.retry {
			report.Failed--
		} else {
			report.Done++
		}
		switch c.result.State {
		case library.Written:
			report.Written++
			if strings.HasPrefix(c.result.Note, library.IndexRepairPrefix) {
				report.ToRepair++
			} else if strings.HasPrefix(c.result.Note, library.IndexRescanPrefix) {
				rescan++
			}
		case library.Failed:
			report.Failed++
		case library.Skipped:
			report.Skipped++
			if strings.HasPrefix(c.result.Note, reviewPrefix) {
				report.ToReview++
			}
		}
		pending = append(pending, c.result)
		if len(pending) >= cap(pending) || time.Since(committed) > 450*time.Millisecond {
			flush()
		}
		if time.Since(last) > 140*time.Millisecond {
			last = time.Now()
			status := fmt.Sprintf("并发 %d  ·  %s / %s  ·  已写入 %s  ·  跳过 %s  ·  失败 %s", workers, count(report.Done), count(report.Total), count(report.Written), count(report.Skipped), count(report.Failed))
			if j.retry {
				status = fmt.Sprintf("重试 %s / %s  ·  已写入 %s  ·  剩余失败 %s", count(processed), count(b.Failed), count(report.Written), count(report.Failed))
			}
			if seconds := time.Since(start).Seconds(); seconds >= 1 && processed > 1 {
				status += fmt.Sprintf("  ·  %.1f 首/秒", float64(processed)/seconds)
			}
			progress(status)
		}
	}
	flush()
	if e := <-feedErr; e != nil && ctx.Err() == nil {
		report.Issue = "读取队列失败 · " + e.Error()
	}
	if rescan > 0 && report.Issue == "" {
		report.Issue = count(rescan) + " 首歌曲已写入，但未能记录修复信息。请重新扫描这些文件。"
	}
	return report
}

func (a *App) feed(ctx context.Context, started int64, state int, profile string, tasks chan<- task) error {
	var cursor int64
	for {
		items, err := a.db.WorkPage(ctx, started, cursor, state, profile)
		if err != nil || len(items) == 0 {
			return err
		}
		for _, w := range items {
			select {
			case tasks <- task{w.WorkItem, w.Track}:
				cursor = w.Seq
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

func (a *App) doTask(ctx context.Context, t task, j job) completed {
	var note string
	var wrote bool
	var err error
	if t.track.ID == 0 {
		note = "已移出曲库"
	} else if t.item.InputChanged || (j.previous.Started != 0 && t.track.Modified < 0 && t.item.FileKey == "") {
		note = "文件、草稿已变化或旧任务缺少版本，请重新选曲确认"
	} else if j.drafts && a.journal != nil && a.db.EditVersion(t.track.ID) != t.item.Edit {
		note = "另一窗口已更改草稿，请重新核对"
	} else {
		note, wrote, err = a.process(ctx, t.track, j)
	}
	v := library.Outcome{ID: t.item.ID, Note: note, State: library.Skipped}
	switch {
	case err != nil:
		v.State = library.Failed
		if note != "" {
			v.Note += " · "
		}
		v.Note += err.Error()
	case wrote:
		v.State = library.Written
	}
	return completed{library.QueueResult{Seq: t.item.Seq, Outcome: v}, wrote}
}

// Linked files and shared playlists must move as one transaction.
func (a *App) renameSelection(ctx context.Context, plans []library.RenamePlan, saved func(int64)) jobReport {
	report := jobReport{BatchStats: library.BatchStats{Started: time.Now().UnixNano(), Total: len(plans)}}
	err := a.db.RenameBatch(ctx, plans)
	items := make([]library.Outcome, 0, 128)
	for _, p := range plans {
		item := library.Outcome{ID: p.ID}
		if err != nil {
			item.State, item.Note = library.Failed, err.Error()
			report.Failed++
		} else {
			saved(p.ID)
			item.State = library.Written
			item.Note = fmt.Sprintf("%s · 外置歌词 %d 份 · 播放列表 %d 份", p.To, len(p.Lyrics), len(p.Playlists))
			if p.Warning != "" {
				item.Note += " · " + p.Warning
			}
			report.Written++
		}
		report.Done++
		items = append(items, item)
		if len(items) == cap(items) || report.Done == report.Total {
			if report.Issue == "" {
				if e := a.db.SaveOutcomes(a.ctx, report.BatchStats, items); e != nil {
					report.Issue = "结果未能完整记录 · " + e.Error()
				}
			}
			items = items[:0]
		}
	}
	return report
}
