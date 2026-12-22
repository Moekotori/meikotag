package uiapp

import "github.com/egoist/mygo/ui"

// Open a real command with a short hint. Importing, selecting or editing a
// track never inserts a step banner or displaces the user's current row.
func (a *App) guideMenu(m *ui.Menu) {
	m.Item("添加文件夹…").Subtitle("也可以把音乐或文件夹拖进窗口").Shortcut(ui.Cmd|ui.Shift, ui.KeyO).
		OnClick(func() { a.pick(true) })
	m.Item("打开歌词…").Subtitle("单独编辑歌词文件，稍后可以配上音频").Shortcut(ui.Cmd|ui.Shift, ui.KeyL).
		OnClick(a.pickLyrics)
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
		m.Submenu("筛选与批量整理", func(sub *ui.Menu) {
			sub.Item(filtersMode+"…").Subtitle("按缺失字段、文字或数值范围找歌").Shortcut(ui.Cmd|ui.Shift, ui.KeyF).OnClick(func() { a.openSheet(filtersMode) })
			sub.Item(actionsMode+"…").Subtitle("先试算，再逐首核对并暂存").Shortcut(ui.Cmd, ui.KeyH).Disabled(off).OnClick(func() { a.openSheet(actionsMode) })
			sub.Item(columnsMode+"…").Subtitle("显示碟号、音轨、厂牌或自定义标签").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { a.openSheet(columnsMode) })
			sub.Item(artworkMode + "…").Subtitle("统一主图或逐首压缩已有封面").Disabled(off).OnClick(func() { a.openSheet(artworkMode) })
		})
		m.Item("粘贴曲目表…").Subtitle("按列表顺序填入曲名、艺术家等标签").Shortcut(ui.Cmd, ui.KeyI).
			Disabled(off).OnClick(func() { a.organize(pasteMode) })
		m.Item("整专匹配…").Subtitle("搜索专辑，核对曲序和标签差异").Shortcut(ui.Cmd|ui.Shift, ui.KeyM).
			Disabled(off).OnClick(func() { a.organize(albumMode) })
		m.Item("查看未保存的修改").Subtitle("双击曲名可编辑，Ctrl+Z 撤销，Ctrl+S 保存").Disabled(a.dirty.PeekLen() == 0).
			OnClick(func() { a.search.Set(""); a.filter.Set("dirty") })
	}
	m.Separator()
	m.Item("快捷键").Shortcut(0, ui.KeyF1).OnClick(func() { a.help.Set(true) })
	m.Item("关于 MeikoTag").Subtitle("版本、更新与作者").OnClick(a.showAbout)
}
