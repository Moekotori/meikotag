package uiapp

import (
	"fmt"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

func (p *reviewPlan) linkSummary() string {
	n, entries := 0, 0
	lists := map[string]bool{}
	for i := range p.rows {
		r := &p.rows[i]
		if !r.selected || !r.ready() {
			continue
		}
		n += len(r.rename.Lyrics)
		for _, l := range r.rename.Playlists {
			lists[l.Path] = true
			entries += l.Entries
		}
	}
	return fmt.Sprintf("   ·   外置歌词 %d 份   ·   播放列表 %d 份，共 %d 处", n, len(lists), entries)
}

func showLinkedRename(p library.RenamePlan) {
	ui.Text(filepath.Dir(p.From)).Style(caption).Tooltip(p.From)
	ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
		ui.Text("新文件名").Style(caption)
		ui.Text(filepath.Base(p.To)).Style(subhead, grow, s.TextColor(blue), s.MaxLines(2)).Tooltip(p.To)
	})
	if p.Warning != "" {
		ui.Text(p.Warning+"。手动勾选可跳过未核对的歌单。").Style(caption, s.TextColor(amber), s.MaxLines(3)).Tooltip(p.Warning)
	}
	ui.Box().Style(rule)
	n := len(p.Lyrics) + len(p.Playlists)
	if n == 0 {
		ui.Text("没有找到需要联动的歌词或播放列表。").Style(caption, s.MaxLines(2))
		return
	}
	ui.Text(fmt.Sprintf("外置歌词 %d 份   ·   播放列表 %d 份", len(p.Lyrics), len(p.Playlists))).Style(subhead)
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		ui.Row().Style(s.Height(58), s.Gap(10), rowline).Children(func() {
			if i < len(p.Lyrics) {
				m := p.Lyrics[i]
				icon("captions", 16).Style(s.TextColor(muted))
				ui.Column().Style(grow, s.Gap(4)).Children(func() {
					ui.Text(filepath.Base(m.From)).Style(caption).Tooltip(m.From)
					ui.Text("→  "+filepath.Base(m.To)).Style(label, s.TextColor(blue)).Tooltip(m.To)
				})
				return
			}
			l := p.Playlists[i-len(p.Lyrics)]
			icon("list-music", 16).Style(s.TextColor(muted))
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text(filepath.Base(l.Path)).Style(label).Tooltip(l.Path)
				ui.Text(filepath.Dir(l.Path)).Style(caption).Tooltip(l.Path)
			})
			ui.Text(fmt.Sprintf("更新 %d 处", l.Entries)).Style(caption, s.TextColor(blue), s.NoShrink(true))
		})
	}).RowHeight(58).Style(grow).Label("关联歌词和播放列表")
}
