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
	Search(context.Context, match.Query, string, func(match.Result)) match.Result
	SearchBatch(context.Context, match.Query, string, int) match.Result
	Resolve(context.Context, match.Candidate, string) match.Resolved
	ResolveBatch(context.Context, []match.Candidate, string, int, media.Record, bool) (match.Resolved, string)
	Complete(context.Context, match.Resolved, []match.Candidate, string, int, media.Record, bool) match.Resolved
}
type scopeChoice struct{ id, name string }

var scopes = []scopeChoice{{match.All, "全部内容"}, {match.OnlyTags, "仅标签"}, {match.OnlyLyrics, "仅歌词"}, {match.OnlyCover, "仅封面"}}

type matchPanel struct {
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
	scope := match.All
	switch a.tab.Peek() {
	case "lyrics":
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
	q := matchQuery(r, fallback)
	p := &matchPanel{
		editor: e, desk: desk, local: &r, scope: ui.NewSignal(scope), title: ui.NewSignal(q.Title), artist: ui.NewSignal(q.Artist),
		result: ui.NewSignal[*match.Result](nil), selected: ui.NewSignal(""), detail: ui.NewSignal[*match.Resolved](nil),
		reason: ui.NewSignal(""), chosen: ui.NewSet[string](), query: q,
	}
	a.popMatch.Set(p)
	a.searchOnline(p)
}
func (a *App) searchOnline(p *matchPanel) {
	if p.cancel != nil {
		p.cancel()
	}
	if p.abort != nil {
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
	p.result.Set(nil)
	p.detail.Set(nil)
	p.selected.Set("")
	p.chosen.Clear()
	p.reason.Set("")
	p.manual = false
	p.automatic = false
	receive := func(r match.Result) {
		if a.popMatch.Peek() != p || p.seq != seq {
			return
		}
		p.result.Set(&r)
		if p.manual || len(r.List) == 0 {
			return
		}
		winner := r.List[0]
		if r.Finished == r.Total && a.auto.Peek() && p.track().Format != media.SACD {
			_, reason := match.Automatic(r.List, a.threshold.Peek(), scope == match.OnlyLyrics)
			if revised || q.Title != strings.TrimSpace(p.title.Peek()) || q.Artist != strings.TrimSpace(p.artist.Peek()) {
				reason = "已手动修改检索条件，请确认后应用"
			}
			p.reason.Set(reason)
			p.automatic = reason == ""
		}
		if p.selected.Peek() != candidateKey(winner) {
			a.selectResult(p, winner)
		} else if p.automatic && p.detail.Peek() != nil {
			a.finishAutomatic(p)
		}
	}
	go func() {
		r := a.online.Search(ctx, q, scope, func(r match.Result) { a.c.Post(func() { receive(r) }) })
		if r.Total == 0 && ctx.Err() == nil {
			a.c.Post(func() { receive(r) })
		}
	}()
}
func (a *App) selectResult(p *matchPanel, c match.Candidate) {
	if p.abort != nil {
		p.abort()
	}
	p.detailSeq++
	seq := p.detailSeq
	p.selected.Set(candidateKey(c))
	p.detail.Set(nil)
	p.chosen.Clear()
	scope := p.scope.Peek()
	ctx, cancel := context.WithCancel(a.ctx)
	p.abort = cancel
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(105 * time.Millisecond):
		}
		d := a.online.Resolve(ctx, c, scope)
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
			a.selectDefaults(p)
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
	r := p.track()
	patch := d.ForTrack(p.scope.Peek(), r, a.emptyOnly.Peek())
	keys := slices.Collect(maps.Keys(patch.Tags))
	if patch.ChangeCover {
		keys = append(keys, "$cover")
	}
	p.chosen.Replace(keys...)
}
func (a *App) acceptOnline(p *matchPanel, auto bool) {
	d := p.detail.Peek()
	if d == nil || a.current.Peek() != p.editor || a.writing.Peek() {
		return
	}
	if p.chosen.PeekLen() == 0 {
		p.reason.Set("没有可直接填入的空字段，可手动勾选替换项")
		return
	}
	r := p.track()
	values := d.ForTrack(p.scope.Peek(), r, false)
	for k := range values.Tags {
		if !p.chosen.PeekHas(k) {
			delete(values.Tags, k)
		}
	}
	if !p.chosen.PeekHas("$cover") {
		values.ChangeCover = false
		values.Cover = nil
	}
	if values.Empty() {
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
		source := fmt.Sprintf("%s %d%%", d.Candidate.Source, d.Candidate.Score.Total)
		a.popMatch.Set(nil)
		if err := desk.loadLanes(lanes, false); err != nil {
			desk.importing.Set(&lyricImport{lanes: lanes, files: []string{source, err.Error()}})
			return
		}
		a.c.Toast("歌词已载入时间轴 · " + source)
		return
	}
	a.apply(p.editor, values)
	if p.scope.Peek() == match.OnlyLyrics {
		p.editor.lyricKey.Set("LYRICS")
		a.tab.Set("lyrics")
	}
	a.popMatch.Set(nil)
	v := "已应用到草稿"
	if auto {
		v = "已自动应用到草稿"
	}
	a.c.Toast(fmt.Sprintf("%s · %s %d%% · %d 项", v, d.SourceLabel(), d.Candidate.Score.Total, p.chosen.PeekLen()))
}
func (a *App) matching(p *matchPanel, panel ui.Element) {
	panel.Style(s.Width(1030), s.MaxWidth(s.Percent(94)), s.Height(735), s.MaxHeight(s.Percent(92)), s.Gap(12), s.Padding(22, 24, 20, 24), s.Radius(13), enter)
	ui.OnCleanup(func() {
		if p.cancel != nil {
			p.cancel()
		}
		if p.abort != nil {
			p.abort()
		}
	})
	dialogTitle("cloud-download", "联网补全", func() { a.popMatch.Set(nil) })
	submit := func() { a.searchOnline(p) }
	edited := func() {
		p.automatic = false
		p.manual = true
		p.reason.Set("条件已修改，按 Enter 重新匹配")
	}
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.TextInput(p.title).OnChange(edited).OnSubmit(submit).Label("搜索曲名").Placeholder("曲名").Style(fieldStyle, grow)
		ui.TextInput(p.artist).OnChange(edited).OnSubmit(submit).Label("搜索艺术家").Placeholder("艺术家").Style(fieldStyle, grow)
		action("search", "重新匹配", primary, submit)
	})
	ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		if p.desk != nil {
			ui.Text("仅歌词").Style(subhead, s.TextColor(blue))
		} else {
			tabStrip(scopes, p.scope.Get, func(id string) {
				if p.scope.Peek() != id {
					p.scope.Set(id)
					submit()
				}
			}, 82)
		}
		ui.Spacer()
		ui.Checkbox(a.emptyOnly, "优先填空").OnChange(func() { p.manual = true; a.selectDefaults(p); a.savePrefs() }).Tooltip("默认只选空字段，可单独勾选替换项")
		ui.Checkbox(a.auto, "自动应用").OnChange(func() {
			a.savePrefs()
			if !a.auto.Peek() {
				p.automatic = false
			} else {
				a.searchOnline(p)
			}
		}).Tooltip("无歧义且达到阈值时自动填入草稿")
		ui.Text(func() string { return fmt.Sprintf("≥ %d%%", a.threshold.Get()) }).Style(caption, s.TextColor(blue))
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
					return fmt.Sprintf("%d / %d 个来源", r.Finished, r.Total)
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
				list := ui.List(r.List, candidateKey, func(c match.Candidate, row ui.ListRow) {
					active := func() bool { return p.selected.Get() == candidateKey(c) }
					ui.Row().Style(s.Height(75), s.Gap(10), s.Padding(10, 13), s.Cursor(s.CursorPointer), s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), wash).
						OnClick(func() { p.manual = true; p.automatic = false; p.reason.Set(""); a.selectResult(p, c) }).Children(func() {
						ui.Column().Style(grow, s.Gap(5)).Children(func() {
							ui.Text(c.Title).Style(subhead, s.When(active, s.TextColor(blue)), wash)
							ui.Text(c.Artist + "  ·  " + first(c.Album, "未知专辑")).Style(caption)
							ui.Text(c.Source+"    "+timeCode(c.Millis)).Style(caption, s.FontSize(11))
						})
						ui.Text(fmt.Sprintf("%d%%", c.Score.Total)).Style(figures, s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(confidence(c.Score.Total)), s.NoShrink(true))
					})
				})
				list.RowHeight(75).Style(grow)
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
			ui.Text(strings.Join(r.Problems, "    ")).Style(caption, s.TextColor(amber))
		}
	})
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			if p.reason.Get() != "" {
				return p.reason.Get()
			}
			if p.desk != nil {
				return "只发送曲名和艺术家。所选歌词将载入时间轴，可继续编辑或撤销。"
			}
			return "只发送曲名和艺术家。应用后可继续编辑，保存才写入音频。"
		}).Style(caption, grow)
		action("", "取消", button, func() { a.popMatch.Set(nil) })
		ui.Button(func() string { return fmt.Sprintf("应用所选  ·  %d 项", p.chosen.Len()) }).OnClick(func() { a.acceptOnline(p, false) }).Style(primary, s.Height(39)).Disabled(func() bool { return p.chosen.Len() == 0 || p.detail.Get() == nil })
	})
}
func confidence(score int) s.Color {
	if score >= 90 {
		return green
	}
	if score >= 75 {
		return amber
	}
	return muted
}
func (a *App) matchDiff(p *matchPanel, d *match.Resolved) {
	c := d.Candidate
	score := c.Score
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("匹配度").Style(subhead)
		ui.Text(fmt.Sprintf("%d%%", score.Total)).Style(title, s.TextColor(confidence(score.Total)))
		if score.Warning != "" {
			ui.Text(score.Warning).Style(caption, s.TextColor(amber))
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
		ui.Text(strings.Join(d.Problems, " · ")).Style(caption, s.TextColor(amber))
	}
	r := p.track()
	patch := d.ForTrack(p.scope.Peek(), r, false)
	ui.Box().Style(rule)
	if patch.Empty() {
		ui.Text("该结果没有可应用的差异").Style(label)
		return
	}
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Text("字段").Style(caption, s.Width(114))
		ui.Text("当前值").Style(caption, grow)
		ui.Text("联网结果").Style(caption, grow)
	})
	check := func(k string) {
		on := ui.NewSignal(p.chosen.PeekHas(k))
		ui.Watch(func() bool { return p.chosen.Has(k) }, func(v, _ bool) { on.Set(v) })
		ui.Checkbox(on, "").Label("应用 " + fieldName(k)).OnChange(func() { p.manual = true; p.automatic = false; p.chosen.Set(k, on.Peek()) })
	}
	ui.ScrollView().Style(grow, s.Gap(10)).Children(func() {
		if patch.ChangeCover {
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Width(114), s.Gap(7)).Children(func() { check("$cover"); ui.Text("封面").Style(label) })
				ui.Row().Style(grow).Children(func() {
					ui.DynamicOn(p.editor.cover.Get, func(b *ui.Bitmap) { albumImage(b, 56, 7) })
				})
				ui.Row().Style(grow).Children(func() { albumImage(p.image, 56, 7) })
			})
		}
		keys := slices.Sorted(maps.Keys(patch.Tags))
		slices.SortStableFunc(keys, func(k, l string) int { return priorityField(k) - priorityField(l) })
		for _, k := range keys {
			old := fieldText(k, r.Tags[k])
			next := fieldText(k, patch.Tags[k])
			ui.Column().Style(s.Gap(7), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Height(31)).Children(func() {
					ui.Row().Style(s.Width(114), s.Gap(7)).Children(func() { check(k); ui.Text(fieldName(k)).Style(label).Tooltip(k) })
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
