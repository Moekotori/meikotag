package uiapp

import (
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

// The exercise is opt-in. Keep the real commands available independently
// of the tips and never displace a track in the list.
func (a *App) guideMenu(m *ui.Menu) {
	m.Item("新手练习…").Subtitle("用示例学会填标签和保存，不会改动你的歌曲").OnClick(a.openPractice)
	simple := a.mode.Peek() == simpleMode
	if simple {
		name := "隐藏新手提示"
		if a.hideTips.Peek() {
			name = "显示新手提示"
		}
		m.Item(name).OnClick(func() { a.hideTips.Set(!a.hideTips.Peek()) })
	}
	m.Separator()
	m.Item("选择音乐文件…").Subtitle("可一次选择多首歌曲").Shortcut(ui.Cmd, ui.KeyO).
		OnClick(func() { a.pick(false) })
	m.Item("添加文件夹…").Subtitle("包括子文件夹里的歌曲").Shortcut(ui.Cmd|ui.Shift, ui.KeyO).
		OnClick(func() { a.pick(true) })
	m.Item("打开歌词…").Subtitle("单独编辑歌词文件，稍后可以配上音频").Shortcut(ui.Cmd|ui.Shift, ui.KeyL).
		OnClick(a.pickLyrics)
	m.Submenu("按编码打开歌词", func(sub *ui.Menu) {
		encodingMenu(sub, func(name string) {
			if path := a.chooseFile("打开 "+name+" 歌词", lyrics.Extensions); path != "" {
				a.openLyricFileAs(path, name)
			}
		})
	})
	if a.counts.Peek().All > 0 {
		m.Separator()
		n := a.ids.Peek().Len()
		checked := ui.Untrack(a.numChecked)
		label := "全选当前结果"
		if n > 0 && checked == n {
			label = "取消全选"
		}
		m.Item(label).Subtitle("点序号勾选，按住 Shift 连选").Shortcut(ui.Cmd, ui.KeyA).
			Disabled(n == 0 || a.querying.Peek()).OnClick(a.toggleAll)
		off := a.organizeDisabled()
		albumTools := func(menu *ui.Menu) {
			menu.Item("粘贴曲目表…").Subtitle("按列表顺序填入曲名、艺术家等标签").Shortcut(ui.Cmd, ui.KeyI).
				Disabled(off).OnClick(func() { a.organize(pasteMode) })
			menu.Item("整专匹配…").Subtitle("搜索专辑，核对曲序和标签差异").Shortcut(ui.Cmd|ui.Shift, ui.KeyM).
				Disabled(off).OnClick(func() { a.organize(albumMode) })
		}
		m.Submenu("筛选与批量整理", func(sub *ui.Menu) {
			if simple {
				sub.Item("批量编辑").Shortcut(ui.Cmd, ui.KeyB).Subtitle("勾选歌曲，填入相同的专辑或歌手，先预览差异").
					Disabled(n == 0 || a.querying.Peek()).OnClick(a.beginBatchEdit)
			}
			sub.Item(modeLabel(filtersMode)+"…").Subtitle("按缺失字段、文字或数值范围找歌").Shortcut(ui.Cmd|ui.Shift, ui.KeyF).OnClick(func() { a.openSheet(filtersMode) })
			sub.Item(modeLabel(actionsMode)+"…").Subtitle("先试算，再逐首核对并暂存").Shortcut(rulesModifiers(), ui.KeyH).Disabled(off).OnClick(func() { a.openSheet(actionsMode) })
			sub.Item(modeLabel(columnsMode)+"…").Subtitle("显示碟号、音轨、厂牌或自定义标签").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { a.openSheet(columnsMode) })
			sub.Item(modeLabel(artworkMode)+"…").Shortcut(ui.Cmd|ui.Shift, ui.KeyP).Subtitle("统一主图或逐首压缩已有封面").Disabled(off).OnClick(func() { a.openSheet(artworkMode) })
			if simple {
				sub.Separator()
				a.organizeGroups(sub, off)
				a.quickTagMenu(sub, off)
			}
		})
		if !simple {
			albumTools(m)
		}
		m.Item("查看未保存的修改").Subtitle(keyText("双击曲名可编辑，Ctrl+Z 撤销，Ctrl+S 保存")).Disabled(a.dirty.PeekLen() == 0).
			Shortcut(ui.Cmd|ui.Shift, ui.KeyD).OnClick(a.showDrafts)
	}
	m.Separator()
	m.Item("快捷键").Shortcut(0, ui.KeyF1).OnClick(func() { a.help.Set(true) })
	m.Item("关于 MeikoTag").Subtitle("版本、更新与作者").OnClick(a.showAbout)
}
