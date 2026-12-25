package uiapp

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func (a *App) clearScope() {
	if a.work.scope.Peek() != nil {
		a.work.scope.Set(nil)
		a.work.selectScope = nil
		a.clearChecks()
		a.refresh(0, false)
	}
}

// A filter change already refreshes the list and clears checks. Avoid
// starting another query for the previous filter when leaving a scope.
func (a *App) selectFilter(id string) {
	if a.filter.Peek() != id {
		a.work.scope.Set(nil)
		a.work.selectScope = nil
		a.filter.Set(id)
		return
	}
	if a.work.scope.Peek() != nil {
		a.clearScope()
	} else if a.refreshOnLeave != 0 {
		a.refresh(0, false)
	}
}

func (a *App) scopeBar() {
	ui.DynamicOn(a.work.scope.Get, func(scope *resultScope) {
		if scope == nil {
			return
		}
		ui.Row().Style(s.Margin(0, 16, 7, 16), s.Radius(6), s.Background(tint), s.Padding(2, 6, 2, 11), s.Gap(7), s.NoShrink(true)).Children(func() {
			icon("list-filter", 15).Style(s.TextColor(blue))
			ui.Text(scope.label).Style(label, grow, s.TextColor(blue), s.FontSize(13)).Tooltip(scope.label)
			if scope.skipped > 0 {
				ui.Text(fmt.Sprintf("%d 首未核对", scope.skipped)).Style(caption, s.TextColor(amber)).Tooltip(scope.firstError)
			}
			if scope.filter != nil {
				ui.Show(func() bool { return !a.choosing() && a.ids.Get().Len() > 0 }, func() {
					ui.Button("").Label("对筛选结果应用规则").Style(ghost, smallStyle, s.TextColor(blue), s.NoShrink(true)).Disabled(func() bool { return a.querying.Get() || a.writing.Get() || a.scanning.Get() }).OnClick(func() {
						a.toggleAll()
						a.openSheet(actionsMode)
					}).Children(func() {
						ui.Text(func() string { return "处理这 " + count(a.ids.Get().Len()) + " 首" }).Style(s.NoWrap(true), s.FontWeight(s.Semibold))
					})
				})
				tool("refresh-cw", "按原范围重新筛选", func() { a.applyFilter(scope.base, *scope.filter) }).Disabled(func() bool { return a.writing.Get() || a.scanning.Get() || a.querying.Get() })
				action("", "编辑条件", ghost, func() { a.openSheet(filtersMode) }).Style(smallStyle, s.TextColor(blue))
			}
			tool("x", "清除筛选结果", a.clearScope)
		})
	})
}

func mergedFields(t media.Summary, tags media.Tags, d draft) (media.Summary, media.Tags, error) {
	if !d.onDisk && d.patch.Empty() {
		return t, tags, nil
	}
	if d.stamp != t.Stamp {
		return t, nil, media.ErrChanged
	}
	if len(d.patch.Tags) > 0 {
		merged := make(media.Tags, len(tags)+len(d.patch.Tags))
		maps.Copy(merged, tags)
		maps.Copy(merged, d.patch.Tags)
		tags = merged
	}
	if d.view != nil {
		t.Title, t.Artist, t.Album = d.view.Track.Title, d.view.Track.Artist, d.view.Track.Album
		t.HasCover, t.HasLyrics = d.view.Track.HasCover, d.view.Track.HasLyrics
	}
	if d.patch.ChangeCover {
		t.HasCover = len(d.patch.Cover) > 0
	}
	if d.lyricsKnown {
		t.HasLyrics = d.hasLyrics
	}
	return t, tags, nil
}

type fieldSource struct {
	db     *library.Store
	reader *library.FieldReader
	drafts changeset
}

func (a *App) fieldSource() fieldSource {
	return fieldSource{a.db, a.work.fields, maps.Clone(a.drafts)}
}

// All row visits happen off the UI thread, after releasing the SQLite
// reader for each page. A file that could not be checked never tests empty.
func (src fieldSource) walk(ctx context.Context, ids library.Order, details bool, visit func(media.Summary, media.Tags, error) error) error {
	for start := 0; start < ids.Len(); start += pageSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := ids.Copy(start, min(start+pageSize, ids.Len()))
		page, err := src.db.Page(ctx, batch)
		if err != nil {
			return err
		}
		var restore []int64
		needText := details
		if len(src.drafts) > 0 {
			for _, id := range batch {
				if d := src.drafts[id]; d.onDisk {
					restore = append(restore, id)
					needText = needText || d.view == nil
				}
			}
		}
		text, err := src.db.DraftTexts(ctx, restore, needText)
		if err != nil {
			return err
		}
		for _, id := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			t, ok := page[id]
			var tags media.Tags
			var e error
			if !ok {
				t.ID = id
				e = media.ErrChanged
			} else if details || t.Modified < 0 {
				t, tags, e = src.reader.Checked(ctx, t)
			}
			d := src.drafts[id]
			if e == nil && d.onDisk {
				if row, ok := text[id]; !ok {
					e = library.ErrEditChanged
				} else {
					e = row.Err
					d.stamp, d.patch = row.Stamp, media.Patch{Tags: row.Tags}
					if d.view == nil && e == nil {
						d.view = library.ProjectDraft(t, row.Tags, t.HasLyrics, t.HasCover)
					}
				}
			}
			if e == nil {
				t, tags, e = mergedFields(t, tags, d)
			}
			if err := visit(t, tags, e); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}
func (a *App) applyFilter(base library.Order, v recipe) {
	if a.writing.Peek() || a.scanning.Peek() || a.querying.Peek() {
		return
	}
	predicate, err := v.Rules.Where.Compile()
	if err != nil {
		a.notice(err)
		return
	}
	if len(v.Rules.Where.Rows) == 0 {
		a.c.Toast("请添加筛选条件")
		return
	}
	source := a.fieldSource()
	a.work.dialog.Set(nil)
	a.work.lastFilter.set(v)
	a.savePrefsSoon()
	a.writing.Set(true)
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.status.Set("正在按条件核对曲目…")
	go func() {
		defer cancel()
		scope := &resultScope{base: base, filter: &v}
		matched := make([]int64, 0, min(1024, base.Len()))
		last := time.Now()
		seen := 0
		err := source.walk(ctx, base, predicate.NeedsTags(), func(t media.Summary, tags media.Tags, e error) error {
			seen++
			if e != nil {
				scope.skipped++
				if scope.firstError == "" {
					scope.firstError = t.Path + " · " + e.Error()
				}
			} else if predicate.Match(t, tags) {
				matched = append(matched, t.ID)
			}
			if time.Since(last) > 165*time.Millisecond {
				last = time.Now()
				msg := fmt.Sprintf("正在筛选 · 已核对 %d / %d 首 · 符合 %d 首", seen, base.Len(), len(matched))
				a.c.Post(func() {
					if ctx.Err() == nil {
						a.status.Set(msg)
					}
				})
			}
			return nil
		})
		if err == nil {
			scope.ids = library.IndexedIDs(matched)
			scope.label = fmt.Sprintf("%s   ·   %s / %s 首", first(v.Name, conditionSummary(v.Rules.Where)), count(scope.ids.Len()), count(base.Len()))
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				if err != context.Canceled {
					a.notice(err)
				}
				if a.ctx.Err() == nil {
					a.work.dialog.Set(&sheetRequest{initial: v, base: base})
				}
				return
			}
			a.clearChecks()
			a.work.scope.Set(scope)
			a.refresh(0, true)
		})
	}()
}

func conditionSummary(f organize.Filter) string {
	labels := make([]string, 0, len(f.Rows))
	for _, c := range f.Rows {
		detail := c.Value
		if c.Op == "range" {
			detail += "–" + c.High
		}
		if c.Op == "set" || c.Op == "empty" {
			detail = ""
		}
		labels = append(labels, displayField(c.Field)+opTitle(c.Op)+detail)
	}
	join := " 且 "
	if f.Any {
		join = " 或 "
	}
	return strings.Join(labels, join)
}

func (a *App) selectReport(r *jobReport, state int, name string) {
	if a.writing.Peek() {
		return
	}
	go func() {
		ids, err := a.db.ReportSelection(a.ctx, r.Started, state)
		a.c.Post(func() {
			if a.report.Peek() != r || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			a.report.Set(nil)
			a.clearChecks()
			a.search.Set("")
			a.filter.Set("all")
			scope := &resultScope{ids: ids, label: "上次批量处理 · " + name}
			a.work.selectScope = scope
			a.work.scope.Set(scope)
			a.refresh(0, true)
		})
	}()
}
