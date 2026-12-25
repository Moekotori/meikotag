package uiapp

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"maps"
	"meikotag/internal/media"
	"strings"
)

func workFields(tags media.Tags, parts []media.Tags, choice int) media.Tags {
	if choice <= 0 || choice > len(parts) {
		return tags
	}
	v := maps.Clone(tags)
	delete(v, "WORK")
	delete(v, "MUSICBRAINZ_WORKID")
	maps.Copy(v, parts[choice-1])
	return v
}

func (p *reviewPlan) workMenu(row, source int) {
	parts := p.opt.works[source]
	if len(parts) < 2 {
		return
	}
	choice := p.opt.workChoice[source]
	action("list-music", fmt.Sprintf("选择作品和乐章 · %d 组", len(parts)), gentle, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
		pick := func(n int) {
			if p.opt.workChoice == nil {
				p.opt.workChoice = make(map[int]int)
			}
			p.opt.workChoice[source] = n
			p.pairRow(row)
			p.rev.Update(inc)
		}
		workOptions(m, parts, choice, pick)
	})
}

func workOptions(m *ui.Menu, parts []media.Tags, choice int, pick func(int)) {
	m.Item("仅保留作品列表，不指定乐章").Checked(choice < 0).OnClick(func() { pick(-1) })
	for i, part := range parts {
		title := strings.TrimSpace(part.First("WORK") + "   " + part.First("MOVEMENTNUMBER") + " " + part.First("MOVEMENT"))
		m.Item(title).Subtitle(part.First("MUSICBRAINZ_WORKID") + "  " + part.First("MUSICBRAINZ_PARENTWORKID")).Checked(choice == i+1).OnClick(func() { pick(i + 1) })
	}
}
