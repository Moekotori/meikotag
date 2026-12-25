package uiapp

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
)

func (p *reviewPlan) unmatchedTracks() []string {
	used := make([]bool, len(p.opt.tracks))
	for _, l := range p.links {
		if l.Index >= 0 && l.Index < len(used) {
			used[l.Index] = true
		}
	}
	var missing []string
	for i, t := range p.opt.tracks {
		if used[i] {
			continue
		}
		artist := t.Tags.First("ARTIST")
		if artist != "" {
			artist = "  ·  " + artist
		}
		missing = append(missing, fmt.Sprintf("CD %s  ·  %s   %s%s", first(t.Tags.First("DISCNUMBER"), "1"), first(t.Tags.First("TRACKNUMBER"), fmt.Sprint(i+1)), t.Tags.First("TITLE"), artist))
	}
	return missing
}
func (a *App) missingTracksMenu(p *reviewPlan) {
	action("list-checks", "缺曲清单", ghost, nil).Style(smallStyle).Tooltip("按当前配对列出曲目表剩余项。选区不完整时，请核对实际文件。").Menu(func(m *ui.Menu) {
		items := p.unmatchedTracks()
		if len(items) == 0 {
			pending := 0
			for _, l := range p.links {
				if !l.Trusted || l.Index < 0 {
					pending++
				}
			}
			if pending > 0 {
				m.Item(fmt.Sprintf("返回曲目已分配，仍有 %d 份文件待核对", pending)).Disabled(true)
			} else {
				m.Item("来源返回的曲目已全部配对").Disabled(true)
			}
			return
		}
		m.Item(fmt.Sprintf("复制 %d 首未配对曲目", len(items))).OnClick(func() { a.c.Clipboard().SetText(strings.Join(items, "\r\n")); a.c.Toast("已复制缺曲清单") })
		m.Separator()
		add := func(sub *ui.Menu, rows []string) {
			for _, line := range rows {
				sub.Item(line).Disabled(true)
			}
		}
		if len(items) <= 18 {
			add(m, items)
			return
		}
		for i := 0; i < len(items); i += 18 {
			end := min(i+18, len(items))
			m.Submenu(fmt.Sprintf("%d – %d", i+1, end), func(sub *ui.Menu) { add(sub, items[i:end]) })
		}
	})
}
