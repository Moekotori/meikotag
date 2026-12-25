package uiapp

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func sourceProgress(r match.Result) string {
	failed := len(r.Failed())
	status := fmt.Sprintf("成功 %d · 失败 %d", max(0, r.Finished-failed), failed)
	if r.Finished < r.Total {
		status += fmt.Sprintf(" · 等待 %d", r.Total-r.Finished)
	}
	return status
}

func (a *App) onlineOptions() match.Options {
	return match.Options{QQ: a.qq.Peek(), AMLL: a.amll.Peek(), Smart: a.smart.Peek()}
}

// Keep only selected values, never a full copy of every candidate cover.
type fieldPick struct {
	ids                match.EditionIDs
	key, source, title string
	value              []string
	cover              []byte
}

func (p *matchPanel) clearPicks() {
	if p.pickRev == nil {
		p.pickRev = ui.NewSignal(0)
	}
	p.picks = make(map[string]fieldPick)
	p.chosen.Clear()
	p.pickRev.Update(inc)
}
func (p *matchPanel) using(d *match.Resolved, k string) bool {
	x, ok := p.picks[k]
	return ok && x.key == candidateKey(d.Candidate)
}
func (p *matchPanel) chooseField(d *match.Resolved, patch media.Patch, k string, on bool) {
	if p.picks == nil {
		p.clearPicks()
	}
	if on {
		item := fieldPick{ids: d.Candidate.Edition(), key: candidateKey(d.Candidate), source: d.Candidate.Source, title: d.Candidate.Title}
		if k == coverChange && d.CoverFrom != "" {
			item.source = d.CoverFrom
		}
		if media.IsLyrics(k) && d.LyricsFrom != "" {
			item.source = d.LyricsFrom
		}
		if k == "LYRICS:WORD" && d.WordSource != "" {
			item.source = d.WordSource
		}
		if k == coverChange {
			item.cover = patch.Cover
		} else {
			item.value = patch.Tags[k]
		}
		p.picks[k] = item
	} else {
		delete(p.picks, k)
	}
	p.chosen.Set(k, on)
	p.pickRev.Update(inc)
}
func (p *matchPanel) pickConflict() string {
	local := match.EditionOf(p.track().Tags)
	// Lyrics can come from another release of the same recording.
	seen := make(map[string]match.EditionIDs)
	for k, v := range p.picks {
		if issue := local.Conflict(v.ids, media.IsLyrics(k)); issue != "" {
			return issue
		}
		for other, id := range seen {
			if issue := id.Conflict(v.ids, media.IsLyrics(other) || media.IsLyrics(k)); issue != "" {
				return issue
			}
		}
		seen[k] = v.ids
	}
	return ""
}
func (p *matchPanel) combined() media.Patch {
	out := media.Patch{Tags: media.Tags{}}
	for k, v := range p.picks {
		if k == coverChange {
			out.ChangeCover = true
			out.Cover = v.cover
		} else {
			out.Tags[k] = v.value
		}
	}
	return out
}
func (p *matchPanel) sources() string {
	var names []string
	for _, v := range p.picks {
		if !slices.Contains(names, v.source) {
			names = append(names, v.source)
		}
	}
	slices.Sort(names)
	return strings.Join(names, "、")
}

func (a *App) picksMenu(p *matchPanel) {
	action("list-checks", "已选来源", ghost, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
		keys := p.chosen.PeekKeys()
		slices.Sort(keys)
		for _, k := range keys {
			item := p.picks[k]
			name := fieldName(k)
			if k == coverChange {
				name = "封面"
			}
			m.Item(name + "  ·  " + item.source).Subtitle(item.title + "   点击取消").Checked(true).OnClick(func() {
				p.manual = true
				p.automatic = false
				delete(p.picks, k)
				p.chosen.Delete(k)
				p.pickRev.Update(inc)
			})
		}
		m.Separator()
		m.Item("仅用当前候选").Subtitle("重新按填空偏好勾选").Disabled(p.detail.Peek() == nil).OnClick(func() {
			p.manual, p.automatic = true, false
			p.clearPicks()
			a.selectDefaults(p)
		})
		m.Item("清空勾选").OnClick(func() { p.manual = true; p.automatic = false; p.clearPicks() })
	}).Disabled(func() bool { return p.chosen.Len() == 0 })
}
func (a *App) searchTools(p *matchPanel, submit func()) {
	action("sliders-horizontal", "来源与记录", button, nil).Menu(func(m *ui.Menu) {
		pref := func(title, note string, v *ui.Signal[bool]) {
			m.Item(title).Subtitle(note).Checked(v.Peek()).OnClick(func() {
				v.Set(!v.Peek())
				a.savePrefs()
				p.manual = true
				p.automatic = false
				p.reason.Set("重新匹配后使用新来源设置")
			})
		}
		pref("QQ 音乐", "同时查询歌曲、歌词和封面", a.qq)
		pref("AMLL 逐字歌词", "按所选平台歌曲编号获取 TTML", a.amll)
		pref("智能补搜", "可追加简化关键词、专辑名和艺术家", a.smart)
		m.Separator()
		if r := p.result.Peek(); r != nil {
			for _, rep := range r.Reports {
				text := strings.Join(rep.Attempts, " · ")
				if rep.Error != "" {
					text += " · " + rep.Error
				}
				m.Item(fmt.Sprintf("%s   %d 条", rep.Name, rep.Count)).Subtitle(text).Disabled(true)
			}
		}
		m.Item("按当前条件重新匹配").OnClick(submit)
	})
}
func (a *App) groupedResults(p *matchPanel, r *match.Result) {
	groups := match.Group(r.List)
	// Expanding a group exposes all originals. Selection follows the actual
	// source ID, not the highest-ranked member of a regrouped list.
	if p.expanded == nil {
		p.expanded = ui.NewSet[string]()
	}
	ui.Dynamic(func() {
		names := map[string]string{}
		nested := map[string]bool{}
		var items []match.Candidate
		for _, g := range groups {
			first := g[0]
			id := candidateKey(first)
			items = append(items, first)
			if len(g) == 1 {
				continue
			}
			open := p.expanded.Has(id)
			if open {
				names[id] = "收起"
			} else {
				names[id] = fmt.Sprintf("+%d", len(g)-1)
			}
			if open {
				for _, member := range g[1:] {
					items = append(items, member)
					nested[candidateKey(member)] = true
				}
			}
		}
		choose := func(c match.Candidate) {
			p.manual, p.automatic = true, false
			p.reason.Set("")
			a.selectResult(p, c)
		}
		list := ui.List(items, candidateKey, func(c match.Candidate, row ui.ListRow) {
			key := candidateKey(c)
			active := func() bool { return p.selected.Get() == key }
			ui.Row().Style(s.Height(75), s.Gap(7), s.Padding(10, 12), s.When(nested[key], s.Padding(10, 12, 10, 30)), s.Cursor(s.CursorPointer), s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), wash).
				OnClick(func() { choose(c) }).Children(func() {
				ui.Column().Style(grow, s.Gap(5)).Children(func() {
					ui.Text(c.Title).Style(subhead, s.When(active, s.TextColor(blue)), wash)
					ui.Text(c.Artist + "  ·  " + first(c.Album, "未知专辑")).Style(caption)
					detail := strings.TrimSpace(c.Source + "    " + timeCode(c.Millis) + "    " + c.Tags.First("RELEASECOUNTRY") + " " + c.Tags.First("DATE"))
					if num := c.Tags.First("TRACKNUMBER"); num != "" {
						detail += "  ·  " + first(c.Tags.First("DISCNUMBER"), "1") + "-" + num
					}
					ui.Text(detail).Style(caption, s.FontSize(11), s.SingleLine(true)).Tooltip(strings.TrimSpace(detail + "  " + c.Tags.First("MUSICBRAINZ_ALBUMID") + "  " + c.Tags.First("MUSICBRAINZ_RELEASETRACKID")))
				})
				if t := names[key]; t != "" {
					action("", t, ghost, func() { p.expanded.Toggle(key) }).Style(smallStyle, s.Padding(0, 6), s.TextColor(blue)).Tooltip("切换相同录音的其他来源")
				}
				ui.Text(fmt.Sprintf("%d%%", c.Score.Total)).Style(figures, s.FontSize(16), s.FontWeight(s.Bold), a.confidence(c.Score, p.scope.Peek()), s.NoShrink(true))
			})
		}).RowHeight(75)
		list.Style(grow).Label("歌曲候选").Tooltip(keyText("Alt+↑ / ↓ 切换歌曲"))
		candidateKeys(len(items), func() int {
			selected := p.selected.Peek()
			return slices.IndexFunc(items, func(c match.Candidate) bool { return candidateKey(c) == selected })
		}, func(i int) {
			choose(items[i])
			list.ScrollTo(i, 0)
		})
	})
}
