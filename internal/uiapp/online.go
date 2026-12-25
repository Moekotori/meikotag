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
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type onlineClient interface {
	ArtistPortrait(context.Context, string) ([]byte, error)
	SearchWith(context.Context, match.Query, string, match.Options, *match.Result, func(match.Result)) match.Result
	ResolveWith(context.Context, match.Candidate, string, match.Options) match.Resolved
	ProposeRouted(context.Context, media.Record, match.Result, string, match.Options, int, bool) (match.RoutedProposal, error)
	Albums(context.Context, string, string, string) ([]match.Album, error)
	AlbumCover(context.Context, match.Album) ([]byte, error)
	AlbumTracks(context.Context, match.Album) ([]match.Candidate, error)
	Search(context.Context, match.Query, string, func(match.Result)) match.Result
	SearchBatch(context.Context, match.Query, string, int) match.Result
	Resolve(context.Context, match.Candidate, string) match.Resolved
	ResolveBatch(context.Context, []match.Candidate, string, int, media.Record, bool) (match.Resolved, string)
	Complete(context.Context, match.Resolved, []match.Candidate, string, int, media.Record, bool) match.Resolved
}
type scopeChoice struct{ id, name string }

var scopes = []scopeChoice{{match.All, "全部内容"}, {match.OnlyTags, "仅标签"}, {match.OnlyLyrics, "仅歌词"}, {match.OnlyCover, "仅封面"}}

type matchPanel struct {
	review               *manualMatch
	expanded             *ui.Set[string]
	picks                map[string]fieldPick
	pickRev              *ui.Signal[int]
	lastQuery            match.Query
	lastScope            string
	options              match.Options
	editor               *editor
	desk                 *lyricDesk
	local                *media.Record
	scope, title, artist *ui.Signal[string]
	result               *ui.Signal[*match.Result]
	detail               *ui.Signal[*match.Resolved]
	selected, reason     *ui.Signal[string]
	chosen               *ui.Set[string]
	query                match.Query
	cancel, abort        context.CancelFunc
	seq, detailSeq       int
	manual               bool
	automatic            bool
	image                *ui.Bitmap
}

func (p *matchPanel) track() media.Record {
	if p.local != nil {
		return *p.local
	}
	return p.editor.track()
}

func candidateKey(c match.Candidate) string { return c.Source + "|" + c.ID }
func (a *App) matchCurrentTab() {
	scope := first(a.choices.MatchScope, match.All)
	switch a.tab.Peek() {
	case "lyrics", "preview":
		scope = match.OnlyLyrics
	case "cover":
		scope = match.OnlyCover
	}
	a.startMatch(scope)
}
func matchQuery(r media.Record, fallback media.Tags) match.Query {
	if r.Title == "" {
		r.Title = fallback.First("TITLE")
	}
	if r.Artist == "" {
		r.Artist = strings.Join(fallback["ARTIST"], " / ")
	}
	if r.Album == "" {
		r.Album = fallback.First("ALBUM")
	}
	q := match.FromTrack(r)
	if q.ISRC == "" {
		q.ISRC = fallback.First("ISRC")
	}
	return q
}
func (a *App) startMatch(scope string) {
	e := a.current.Peek()
	if e == nil || a.writing.Peek() {
		return
	}
	if e.lyricsOnly {
		scope = match.OnlyLyrics
	}
	var fallback media.Tags
	if len(e.echo) > 0 && e.echo[0].Warning == "" {
		fallback = e.echo[0].Tags
	}
	r := e.track()
	desk := a.studio.Peek()
	if desk != nil {
		if desk.file != nil || desk.e != e || !desk.main() {
			return
		}
		if len(desk.invalid) > 0 {
			a.c.Toast("请先修正标红的时间")
			return
		}
		scope = match.OnlyLyrics
		// Use the in-progress sheet, including companions inside TTML or
		// ECHO JSON, so automatic fill will not replace pending edits.
		for k, v := range desk.book.Lanes() {
			if v == "" {
				delete(r.Tags, k)
			} else {
				r.Tags[k] = []string{v}
			}
		}
	}
	p := newMatchPanel(e, desk, r, scope, matchQuery(r, fallback))
	a.popMatch.Set(p)
	a.searchOnline(p)
}

func newMatchPanel(e *editor, desk *lyricDesk, r media.Record, scope string, q match.Query) *matchPanel {
	return &matchPanel{
		editor: e, desk: desk, local: &r, scope: ui.NewSignal(scope), title: ui.NewSignal(q.Title), artist: ui.NewSignal(q.Artist),
		result: ui.NewSignal[*match.Result](nil), selected: ui.NewSignal(""), detail: ui.NewSignal[*match.Resolved](nil),
		reason: ui.NewSignal(""), chosen: ui.NewSet[string](), query: q,
	}
}
func (a *App) searchOnline(p *matchPanel) {
	a.queryOnline(p, false)
}
func (a *App) queryOnline(p *matchPanel, retry bool) {
	if p.editor.lyricsOnly {
		p.scope.Set(match.OnlyLyrics)
	}
	var prior *match.Result
	opt := a.onlineOptions()
	if p.review != nil {
		opt = p.review.options
	}
	if retry {
		prior = p.result.Peek()
		if prior == nil || len(prior.Failed()) == 0 || prior.Finished != prior.Total {
			return
		}
		if p.lastScope != p.scope.Peek() || p.options != opt || p.lastQuery.Title != strings.TrimSpace(p.title.Peek()) || p.lastQuery.Artist != strings.TrimSpace(p.artist.Peek()) {
			p.reason.Set("查询条件已更改，请重新匹配")
			return
		}
	}
	if p.cancel != nil {
		p.cancel()
	}
	if p.abort != nil && !retry {
		p.abort()
	}
	p.seq++
	seq := p.seq
	ctx, cancel := context.WithCancel(a.ctx)
	p.cancel = cancel
	q := p.query
	q.Title = strings.TrimSpace(p.title.Peek())
	q.Artist = strings.TrimSpace(p.artist.Peek())
	revised := q.Title != p.query.Title || q.Artist != p.query.Artist
	if revised {
		q.ISRC = ""
		q.FromName = false
	}
	scope := p.scope.Peek()
	p.lastQuery = q
	p.lastScope = scope
	p.options = opt
	if !retry {
		p.result.Set(nil)
		p.detail.Set(nil)
		p.selected.Set("")
		p.clearPicks()
		p.reason.Set("")
		p.manual = false
	} else {
		r := *prior
		r.Reports = slices.DeleteFunc(slices.Clone(prior.Reports), func(v match.SourceReport) bool { return v.Error != "" })
		r.Finished = len(r.Reports)
		r.Problems = nil
		p.result.Set(&r)
		p.reason.Set("重试失败来源，已保留选择")
		p.manual = p.selected.Peek() != ""
	}
	p.automatic = false
	track := p.editor.record.Summary
	manualLyrics := p.editor.lyricsOnly && scope == match.OnlyLyrics
	receive := func(r match.Result) {
		if a.popMatch.Peek() != p || p.seq != seq {
			return
		}
		p.result.Set(&r)
		if p.manual || len(r.List) == 0 {
			return
		}
		winner := r.List[0]
		if r.Finished == r.Total {
			a.recheckAutomatic(p)
		}
		if p.selected.Peek() != candidateKey(winner) {
			a.selectResult(p, winner)
		}
	}
	go func() {
		var err error
		if manualLyrics {
			err = a.db.CheckEcho(ctx, track.ID, track.Path)
		} else {
			err = a.db.CheckCompletion(ctx, track, nil)
		}
		if err != nil {
			a.c.Post(func() {
				if ctx.Err() == nil && a.popMatch.Peek() == p && p.seq == seq {
					a.popMatch.Set(nil)
					a.notice(err)
				}
			})
			return
		}
		r := a.online.SearchWith(ctx, q, scope, opt, prior, func(r match.Result) { a.c.Post(func() { receive(r) }) })
		if r.Total == 0 && ctx.Err() == nil {
			a.c.Post(func() { receive(r) })
		}
	}()
}

// In the simple editor the checked values always belong to the song
// currently shown, including when reviewing a skipped batch item.
func (a *App) simpleMatch(p *matchPanel) bool {
	return p.desk == nil && a.mode.Peek() == simpleMode
}

func (a *App) selectResult(p *matchPanel, c match.Candidate) {
	if p.abort != nil {
		p.abort()
	}
	p.detailSeq++
	seq := p.detailSeq
	key := candidateKey(c)
	simple := a.simpleMatch(p)
	reselect := p.selected.Peek() == key && p.detail.Peek() != nil
	if !p.manual || simple && !reselect {
		p.clearPicks()
	}
	p.selected.Set(key)
	p.detail.Set(nil)
	scope := p.scope.Peek()
	opt := p.options
	ctx, cancel := context.WithCancel(a.ctx)
	p.abort = cancel
	delay := p.manual || p.result.Peek() == nil || p.result.Peek().Finished < p.result.Peek().Total
	go func() {
		if delay {
			select {
			case <-ctx.Done():
				return
			case <-time.After(105 * time.Millisecond):
			}
		}
		d := a.online.ResolveWith(ctx, c, scope, opt)
		b := decode(d.Cover, 180)
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if a.popMatch.Peek() != p || p.detailSeq != seq || ctx.Err() != nil {
				return
			}
			p.image = b
			p.detail.Set(&d)
			if !p.manual || p.chosen.PeekLen() == 0 && !(simple && reselect) {
				a.selectDefaults(p)
			} else {
				// A retry can return an updated lyric or a better cover.
				// Only refresh checked fields from this exact recording.
				patch := d.ForTrack(scope, p.track(), false)
				for k := range p.picks {
					if !p.using(&d, k) {
						continue
					}
					available := k == coverChange && patch.ChangeCover || len(patch.Tags[k]) > 0
					if available || simple {
						p.chooseField(&d, patch, k, available)
					}
				}
			}
			if p.automatic && !p.manual {
				a.finishAutomatic(p)
			}
		})
	}()
}
func (a *App) finishAutomatic(p *matchPanel) {
	d, result := p.detail.Peek(), p.result.Peek()
	if d == nil || result == nil || p.manual || !p.automatic {
		return
	}
	scope, track, empty, threshold := p.scope.Peek(), p.track(), a.emptyOnly.Peek(), a.threshold.Peek()
	if lyrics, cover := d.NeedsFallback(scope, track, empty); !lyrics && !cover {
		a.acceptOnline(p, true)
		return
	}
	if p.abort != nil {
		p.abort()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	p.abort = cancel
	p.detailSeq++
	seq := p.detailSeq
	go func() {
		defer cancel()
		next := a.online.Complete(ctx, *d, result.List, scope, threshold, track, empty)
		if ctx.Err() != nil {
			return
		}
		b := decode(next.Cover, 180)
		a.c.Post(func() {
			if a.popMatch.Peek() != p || p.detailSeq != seq || p.manual || !p.automatic || p.detail.Peek() != d {
				return
			}
			p.selected.Set(candidateKey(next.Candidate))
			p.image = b
			p.detail.Set(&next)
			a.selectDefaults(p)
			a.acceptOnline(p, true)
		})
	}()
}
func (a *App) selectDefaults(p *matchPanel) {
	d := p.detail.Peek()
	if d == nil {
		return
	}
	if reason := a.defaultBlock(p, d.Candidate); reason != "" {
		if !p.manual || p.picks == nil {
			p.clearPicks()
		}
		p.reason.Set(reason + "，请手动勾选字段")
		return
	}
	p.reason.Set("")
	r := p.track()
	empty := a.emptyOnly.Peek()
	if p.review != nil {
		empty = p.review.empty.Peek()
	}
	patch := d.ForTrack(p.scope.Peek(), r, empty)
	if !p.manual || p.picks == nil {
		p.clearPicks()
	} else {
		for k := range p.picks {
			if p.using(d, k) {
				p.chooseField(d, patch, k, false)
			}
		}
	}
	for k := range patch.Tags {
		if _, taken := p.picks[k]; !taken {
			p.chooseField(d, patch, k, true)
		}
	}
	if _, taken := p.picks[coverChange]; patch.ChangeCover && !taken {
		p.chooseField(d, patch, coverChange, true)
	}
}
func (a *App) acceptOnline(p *matchPanel, auto bool) {
	d := p.detail.Peek()
	if d == nil || p.review == nil && a.current.Peek() != p.editor || a.writing.Peek() {
		return
	}
	if p.chosen.PeekLen() == 0 {
		if !d.ForTrack(p.scope.Peek(), p.track(), false).Empty() {
			p.reason.Set("勾选要替换的字段")
		}
		return
	}
	if reason := p.pickConflict(); reason != "" {
		p.reason.Set(reason + "，请取消冲突项或先核对已有标识")
		return
	}
	values := p.combined()
	if p.editor.lyricsOnly {
		values = media.Patch{Tags: values.Tags}
		for key := range values.Tags {
			if !media.IsLyrics(key) {
				delete(values.Tags, key)
			}
		}
	}
	if err := values.Validate(); err != nil {
		a.notice(err)
		return
	}
	if values.Empty() {
		return
	}
	if p.review != nil {
		if !auto {
			a.acceptManualMatch(p, values)
		}
		return
	}
	if desk := p.desk; desk != nil {
		if a.studio.Peek() != desk {
			return
		}
		lanes := make(map[string]string, len(values.Tags))
		for k := range values.Tags {
			lanes[k] = values.Tags.First(k)
		}
		source := p.sources()
		a.popMatch.Set(nil)
		if err := desk.loadLanes(lanes, false); err != nil {
			desk.importing.Set(&lyricImport{lanes: lanes, files: []string{source, err.Error()}})
			return
		}
		a.c.Toast("歌词已载入时间轴 · " + source)
		return
	}
	profile := ""
	if auto && !p.manual && p.editor.patch.Empty() && !p.editor.stale && d.Missing(p.scope.Peek(), p.track(), a.emptyOnly.Peek()) == "" {
		profile = (job{
			source: webSource, options: p.options, threshold: a.threshold.Peek(),
			hideEcho: a.hideEcho.Peek(), emptyOnly: a.emptyOnly.Peek(),
			batchPanel: batchPanel{scope: p.scope.Peek()},
		}).profile()
	}
	a.applyProfile(p.editor, values, profile)
	if p.scope.Peek() == match.OnlyLyrics {
		if ks := values.Tags.LyricsKeys(); len(ks) > 0 {
			p.editor.lyricKey.Set(ks[0])
		}
		a.tab.Set("lyrics")
	}
	a.popMatch.Set(nil)
	v := "已应用到草稿"
	if auto {
		v = "已自动应用到草稿"
	}
	a.c.Toast(fmt.Sprintf("%s · %s · %d 项", v, p.sources(), p.chosen.PeekLen()))
}
func (a *App) matching(p *matchPanel, panel ui.Element) {
	simple := a.simpleMatch(p)
	if p.pickRev == nil {
		p.clearPicks()
	}
	panel.Style(s.Width(1030), s.MaxWidth(s.Percent(94)), s.Height(735), s.MaxHeight(s.Percent(92)), s.Gap(12), s.Padding(22, 24, 20, 24), s.Radius(13), enter)
	ui.OnCleanup(func() {
		if p.cancel != nil {
			p.cancel()
		}
		if p.abort != nil {
			p.abort()
		}
	})
	title := "联网补全"
	if p.review != nil {
		title = "手选匹配"
	}
	dialogTitle("cloud-download", title, func() { a.popMatch.Set(nil) })
	submit := func() { a.searchOnline(p) }
	edited := func() {
		p.automatic = false
		if !p.manual {
			p.clearPicks()
		}
		p.manual = true
		p.reason.Set("条件已修改，按 Enter 重新匹配")
	}
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		input := ui.TextInput(p.title).OnChange(edited).OnSubmit(submit)
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { focusSearch(input, p.title) })
		input.Label("搜索曲名").Placeholder("曲名").Style(fieldStyle, grow)
		ui.TextInput(p.artist).OnChange(edited).OnSubmit(submit).Label("搜索艺术家").Placeholder("艺术家").Style(fieldStyle, grow)
		action("search", "重新匹配", gentle, submit)
		if p.review == nil {
			a.searchTools(p, submit)
		}
	})
	ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		if p.review != nil {
			name := "标签和封面"
			for _, v := range scopes {
				if v.id == p.scope.Peek() {
					name = v.name
				}
			}
			ui.Text(name).Style(subhead, s.TextColor(blue))
		} else if p.desk != nil || p.editor.lyricsOnly {
			ui.Text("仅歌词").Style(subhead, s.TextColor(blue))
		} else {
			tabStrip(scopes, p.scope.Get, func(id string) {
				if p.scope.Peek() != id {
					a.choices.MatchScope = id
					a.savePrefsSoon()
					p.scope.Set(id)
					submit()
				}
			}, 82)
		}
		ui.Spacer()
		empty := a.emptyOnly
		if p.review != nil {
			empty = p.review.empty
		}
		tip := "调整当前候选的默认勾选，保留其他来源的选择"
		if simple {
			tip = "默认只勾选缺少的内容，已有内容可以手动勾选替换"
		}
		ui.Checkbox(empty, "优先填空").OnChange(func() {
			p.manual = true
			p.automatic = false
			a.selectDefaults(p)
			if p.review == nil {
				a.savePrefs()
			}
		}).Tooltip(tip)
		if p.review == nil {
			ui.Checkbox(a.auto, "自动应用").OnChange(func() {
				a.savePrefs()
				a.recheckAutomatic(p)
			}).Tooltip("达到最低匹配度且没有冲突时自动填入草稿")
			ui.Show(func() bool { return !simple || a.auto.Get() }, func() { a.thresholdPicker(p) })
		} else {
			ui.Text("手动确认").Style(caption, s.TextColor(amber))
		}
	})
	ui.Row().Style(grow, s.Align(s.Stretch), border, s.Radius(8), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Style(s.Width(s.Percent(38)), s.Background(mist), s.BorderWidth(0, 1, 0, 0), s.BorderColor(line)).Children(func() {
			ui.Row().Style(s.Height(43), s.Padding(0, 14), s.Gap(9), rowline, s.NoShrink(true)).Children(func() {
				ui.Text(func() string {
					r := p.result.Get()
					if r == nil {
						return "正在匹配…"
					}
					return fmt.Sprintf("候选歌曲  %d", len(r.List))
				}).Style(subhead)
				ui.Spacer()
				ui.Show(func() bool { v := p.result.Get(); return v == nil || v.Finished < v.Total }, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) })
				ui.Text(func() string {
					r := p.result.Get()
					if r == nil {
						return ""
					}
					return sourceProgress(*r)
				}).Style(caption)
			})
			ui.DynamicOn(p.result.Get, func(r *match.Result) {
				if r == nil {
					return
				}
				if len(r.List) == 0 {
					ui.Text("暂无匹配，请调整曲名或艺术家").Style(s.Padding(20), label)
					return
				}
				a.groupedResults(p, r)
			})
		})
		ui.Column().Style(grow, s.Padding(17), s.Gap(12)).Children(func() {
			ui.DynamicOn(p.detail.Get, func(d *match.Resolved) {
				if d == nil {
					ui.Box().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
						ui.Show(func() bool { return p.selected.Get() != "" }, func() { ui.Spinner(); ui.Text("正在获取详情…").Style(label) }, func() { ui.Text("选择候选查看差异").Style(label) })
					})
					return
				}
				ui.Column().Style(grow, s.Gap(12), panelIn).Children(func() { a.matchDiff(p, d) })
			})
		})
	})
	ui.DynamicOn(p.result.Get, func(r *match.Result) {
		if r != nil && len(r.Problems) > 0 {
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Text(strings.Join(r.Problems, "    ")).Style(caption, grow, s.TextColor(amber)).Tooltip(strings.Join(r.Problems, "\n"))
				if len(r.Failed()) > 0 {
					action("refresh-cw", "重试失败来源", ghost, func() { a.queryOnline(p, true) }).Style(smallStyle).Disabled(r.Finished < r.Total)
				}
			})
		}
	})
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			if p.reason.Get() != "" {
				return p.reason.Get()
			}
			if p.detail.Get() == nil || p.chosen.Len() == 0 {
				return ""
			}
			if p.review != nil {
				if p.review.plan != nil {
					return "应用后返回批量预览"
				}
				return "应用到歌曲草稿"
			}
			if p.desk != nil {
				return "载入歌词时间轴"
			}
			if simple {
				return "应用到当前歌曲的草稿"
			}
			return "切换候选会保留勾选"
		}).Style(caption, grow)
		if !simple {
			a.picksMenu(p)
		}
		action("", "取消", button, func() { a.popMatch.Set(nil) })
		apply := func() { a.acceptOnline(p, false) }
		none := func() bool { return p.chosen.Len() == 0 || p.detail.Get() == nil }
		dialogSubmit(apply, none)
		ui.Button(func() string { return fmt.Sprintf("应用所选  ·  %d 项", p.chosen.Len()) }).OnClick(apply).Style(primary, s.Height(39)).Disabled(none).Tooltip(keyText("应用所选  ·  Ctrl+Enter"))
	})
}
func (a *App) matchDiff(p *matchPanel, d *match.Resolved) {
	c := d.Candidate
	score := c.Score
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("匹配度").Style(subhead)
		ui.Text(fmt.Sprintf("%d%%", score.Total)).Style(title, a.confidence(score, p.scope.Peek()))
		if note := first(score.Conflict(p.scope.Peek() == match.OnlyLyrics), score.Hint); note != "" {
			ui.Text(note).Style(caption, s.TextColor(amber))
		} else if score.Version != "" {
			ui.Text(score.Version).Style(caption, s.TextColor(blue))
		}
		ui.Spacer()
		ui.Text(d.SourceLabel()).Style(caption).Tooltip(d.SourceLabel())
	})
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		for i, n := range []int{score.Title, score.Artist, score.Album, score.Duration} {
			v := "未知"
			if n >= 0 {
				v = fmt.Sprintf("%d%%", n)
				if i == 3 {
					v = fmt.Sprintf("%+.2f 秒", float64(score.DeltaMS)/1000)
				}
			}
			ui.Text([]string{"曲名 ", "艺术家 ", "专辑 ", "时长差 "}[i]+v).Style(caption, s.When(n >= 0 && n < 80, s.TextColor(amber)))
		}
	})
	if len(d.Problems) > 0 {
		ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Text(strings.Join(d.Problems, " · ")).Style(caption, grow, s.TextColor(amber)).Tooltip(strings.Join(d.Problems, "\n"))
			action("refresh-cw", "重试详情", ghost, func() { p.manual = true; p.automatic = false; a.selectResult(p, c) }).Style(smallStyle)
		})
	}
	r := p.track()
	patch := d.ForTrack(p.scope.Peek(), r, false)
	ui.Box().Style(rule)
	if patch.Empty() {
		ui.Text("该结果没有可应用的差异").Style(label)
		return
	}
	keys := slices.Sorted(maps.Keys(patch.Tags))
	slices.SortStableFunc(keys, func(k, l string) int { return priorityField(k) - priorityField(l) })
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		p.selectAllFields(d, patch, keys)
		ui.Text("当前值").Style(caption, grow)
		ui.Text("联网结果").Style(caption, grow)
		if p.editor != nil && !p.editor.lyricsOnly && p.desk == nil && p.editor.record.Path != "" {
			tool("tags", "查看当前候选的物理标签", func() {
				p.manual = true
				p.automatic = false
				a.physical.Set(&physicalRequest{record: p.editor.record, draft: p.editor.patch, candidate: patch})
			})
		}
	})
	check := func(k string) {
		on := ui.NewSignal(p.using(d, k))
		ui.Watch(func() bool { p.pickRev.Get(); return p.using(d, k) }, func(v, _ bool) { on.Set(v) })
		name := fieldName(k)
		if k == coverChange {
			name = "封面"
		}
		display := name
		if k == "LYRICS:WORD" && d.WordSource != "" {
			display = d.WordSource + " 逐字"
		}
		ui.Checkbox(on, display).Label("应用 "+name).Style(label, s.Width(114), s.Height(31), s.Overflow(s.Clip)).Tooltip(display).OnChange(func() {
			p.manual, p.automatic = true, false
			p.reason.Set("")
			p.chooseField(d, patch, k, on.Peek())
		})
	}
	ui.ScrollView().Style(grow, s.Gap(10)).Children(func() {
		if patch.ChangeCover {
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				check(coverChange)
				ui.Row().Style(grow).Children(func() {
					ui.DynamicOn(p.editor.cover.Get, func(b *ui.Bitmap) { albumImage(b, 56, 7) })
				})
				ui.Row().Style(grow).Children(func() { albumImage(p.image, 56, 7) })
			})
		}
		for _, k := range keys {
			old := fieldText(k, r.Tags[k])
			next := fieldText(k, patch.Tags[k])
			ui.Column().Style(s.Gap(7), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Height(31)).Children(func() {
					check(k)
					ui.Text(first(strings.SplitN(old, "\n", 2)[0], "—")).Style(caption, grow).Tooltip(first(shorten(old), "空"))
					ui.Text(strings.SplitN(next, "\n", 2)[0]).Style(label, grow, s.TextColor(blue)).Tooltip(shorten(next))
				})
				if media.IsLyrics(k) {
					ui.Text(shorten(next)).Style(s.FontSize(12), s.LineHeight(1.55), s.TextColor(body), s.Background(mist), s.Padding(9), s.Radius(8), s.MaxLines(4))
				}
			})
		}
	})
}

func (p *matchPanel) selectAllFields(d *match.Resolved, patch media.Patch, keys []string) {
	if patch.ChangeCover {
		keys = append(keys, coverChange)
	}
	selectAllBox("全选字段", func() (int, int) {
		p.pickRev.Get()
		selected := 0
		for _, k := range keys {
			if p.using(d, k) {
				selected++
			}
		}
		return selected, len(keys)
	}, func(on bool) {
		p.manual, p.automatic = true, false
		p.reason.Set("")
		for _, k := range keys {
			if p.using(d, k) != on {
				p.chooseField(d, patch, k, on)
			}
		}
	}).Style(caption, s.Width(114), s.Height(31)).Tooltip("全选或取消当前候选的所有差异，包括已有内容")
}

func priorityField(k string) int {
	if media.IsLyrics(k) {
		return 30
	}
	if i := slices.Index(mainFields, k); i >= 0 {
		return i
	}
	return 20
}
func shorten(s string) string {
	n := 0
	for i := range s {
		if n == 230 {
			return s[:i] + "…"
		}
		n++
	}
	return s
}
