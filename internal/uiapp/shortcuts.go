package uiapp

import (
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
)

// F1 reads the same bindings that the current workspace registers. Local
// controls (cells, tabs and dialogs) keep their own, shorter lifetimes.
type hotkey struct {
	name string
	mods ui.Modifiers
	key  ui.Key
	run  func()
}

type keyGroup struct {
	name string
	keys []hotkey
}

func (a *App) bindKeys(groups []keyGroup) {
	if ui.Cmd == ui.Super && a.win != nil {
		a.installMacMenu(groups)
	}
	for _, group := range groups {
		for _, k := range group.keys {
			ui.Shortcut(k.mods, k.key, func() {
				if a.quickKeyDisabled(k) {
					return
				}
				// Holding a key may move the cursor, but must not retrigger a
				// dialog, toggle, save, or stamp on the following line.
				if a.c.ShortcutRepeated() {
					switch k.key {
					case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight, ui.KeyF3, ui.KeyZ, ui.KeyY:
					default:
						return
					}
				}
				a.runKey(k)
			})
		}
	}
}

func (a *App) runKey(k hotkey) {
	// An inline field owns a local value until it is submitted.
	// Stage it before moving focus or opening a modal.
	if a.submitCell != nil && !(k.mods == ui.Cmd && (k.key == ui.KeyP || k.key == ui.KeyLeft || k.key == ui.KeyRight)) {
		a.submitCell(k.run)
		return
	}
	k.run()
}

func (a *App) workspaceKeys(d *lyricDesk) []keyGroup {
	groups := []keyGroup{
		{"通用", []hotkey{
			{"快捷键", 0, ui.KeyF1, func() { a.help.Set(true) }},
			{"偏好设置", ui.Cmd, ui.KeyComma, a.openSettings},
			{"试听或暂停", 0, ui.KeySpace, a.player.toggle},
			{"输入时试听或暂停", ui.Cmd, ui.KeyP, a.player.toggle},
			{"后退 5 秒", ui.Cmd, ui.KeyLeft, func() { a.player.skip(-5000) }},
			{"前进 5 秒", ui.Cmd, ui.KeyRight, func() { a.player.skip(5000) }},
		}},
	}
	if d != nil {
		return append(groups, d.deskKeys()...)
	}
	return append(groups, a.libraryKeys()...)
}

func (a *App) libraryKeys() []keyGroup {
	groups := []keyGroup{
		{"曲库", []hotkey{
			{"添加音乐", ui.Cmd, ui.KeyO, func() { a.pick(false) }},
			{"添加文件夹", ui.Cmd | ui.Shift, ui.KeyO, func() { a.pick(true) }},
			{"独立打开歌词", ui.Cmd | ui.Shift, ui.KeyL, a.pickLyrics},
			{"搜索曲库", ui.Cmd, ui.KeyF, func() { focusSearch(a.searchField, a.search) }},
			{"切换简单与进阶模式", 0, ui.KeyF4, func() {
				if a.mode.Peek() == advancedMode {
					a.mode.Set(simpleMode)
				} else {
					a.mode.Set(advancedMode)
				}
			}},
			{"定位当前曲目", 0, ui.KeyF6, a.openResults},
			{"上一首", ui.Alt, ui.KeyUp, func() { a.stepTrack(-1) }},
			{"下一首", ui.Alt, ui.KeyDown, func() { a.stepTrack(1) }},
			{"全选或取消全选", ui.Cmd, ui.KeyA, a.toggleAll},
			{"退出多选或清空筛选", 0, ui.KeyEscape, a.escapeLibrary},
			{modeLabel(filtersMode), ui.Cmd | ui.Shift, ui.KeyF, func() { a.openSheet(filtersMode) }},
			{modeLabel(columnsMode), ui.Cmd | ui.Shift, ui.KeyC, func() { a.openSheet(columnsMode) }},
			{"在文件夹中显示", ui.Cmd | ui.Shift, ui.KeyE, a.reveal},
		}},
		{"编辑与保存", []hotkey{
			{"保存当前歌曲", ui.Cmd, ui.KeyS, a.save},
			{"保存全部草稿", ui.Cmd | ui.Shift, ui.KeyS, a.saveAll},
			{"查看未保存的歌曲", ui.Cmd | ui.Shift, ui.KeyD, a.showDrafts},
			{"撤销草稿修改", ui.Cmd, ui.KeyZ, func() { a.draftHistory(false) }},
			{"重做草稿修改", ui.Cmd, ui.KeyY, func() { a.draftHistory(true) }},
			{"重做草稿修改", ui.Cmd | ui.Shift, ui.KeyZ, func() { a.draftHistory(true) }},
			{"联网补全", ui.Cmd, matchKey(), a.matchCurrentTab},
			{"详细编辑歌词", ui.Cmd, ui.KeyL, a.editLyrics},
			{"重新读取文件", 0, ui.KeyF5, a.reload},
		}},
		{quickMode, append(a.quickKeys(), hotkey{"设置快捷标签", ui.Cmd | ui.Alt, ui.KeyT, func() { a.organize(quickMode) }})},
		{"批量与整理", []hotkey{
			{"批量编辑", ui.Cmd, ui.KeyB, func() { a.batchShortcut(false) }},
			{"批量补全", ui.Cmd | ui.Shift, ui.KeyB, func() { a.batchShortcut(true) }},
			{modeLabel(actionsMode), rulesModifiers(), ui.KeyH, func() { a.openSheet(actionsMode) }},
			{modeLabel(artworkMode), ui.Cmd | ui.Shift, ui.KeyP, func() { a.openSheet(artworkMode) }},
		}},
	}
	return append(groups, a.organizeKeyGroups()...)
}

func (a *App) organizeKeyGroups() []keyGroup {
	return []keyGroup{
		{"表格与拆分", []hotkey{
			{pasteMode, ui.Cmd, ui.KeyI, func() { a.organize(pasteMode) }},
			{cellsMode, ui.Cmd | ui.Shift, ui.KeyV, func() { a.pasteCells(cellTarget{}) }},
			{"复制所选标签列", ui.Cmd | ui.Alt, ui.KeyC, a.copyCells},
			{splitMode, ui.Cmd | ui.Alt, ui.KeyS, func() { a.organize(splitMode) }},
			{"查看物理标签", ui.Cmd | ui.Alt, ui.KeyI, a.currentPhysical},
		}},
		{"专辑、指纹与响度", []hotkey{
			{fingerprintMode, ui.Cmd | ui.Alt, matchKey(), func() { a.organize(fingerprintMode) }},
			{localPrintMode, ui.Cmd | ui.Alt, ui.KeyF, func() { a.openCollection(localPrintMode) }},
			{albumMode, ui.Cmd | ui.Shift, ui.KeyM, func() { a.organize(albumMode) }},
			{releasesMode, ui.Cmd | ui.Alt, ui.KeyA, func() { a.organize(releasesMode) }},
			{sourceLyricsMode, ui.Cmd | ui.Alt, ui.KeyL, func() { a.organize(sourceLyricsMode) }},
			{discMode, discModifiers(), ui.KeyD, func() { a.organize(discMode) }},
			{folderMode, ui.Cmd | ui.Shift, ui.KeyG, func() { a.organize(folderMode) }},
			{gainMode, ui.Cmd | ui.Alt, ui.KeyG, func() { a.organize(gainMode) }},
			{toneMode, ui.Cmd | ui.Alt, ui.KeyB, func() { a.organize(toneMode) }},
		}},
		{"编号与命名", []hotkey{
			{numberMode, ui.Cmd, ui.KeyN, func() { a.organize(numberMode) }},
			{extractMode, ui.Cmd | ui.Shift, ui.KeyI, func() { a.organize(extractMode) }},
			{renameMode, ui.Cmd, ui.KeyR, func() { a.organize(renameMode) }},
		}},
		{"归档与导出", []hotkey{
			{archiveMode, ui.Cmd | ui.Alt, ui.KeyR, func() { a.organize(archiveMode) }},
			{exportMode, ui.Cmd, ui.KeyE, func() { a.organize(exportMode) }},
			{"导出 M3U8 歌单", ui.Cmd | ui.Alt, ui.KeyE, a.exportPlaylist},
		}},
	}
}

func (a *App) escapeLibrary() {
	switch {
	case ui.Untrack(a.choosing):
		a.clearChecks()
	case a.search.Peek() != "" && !a.c.FocusTakesText():
		a.search.Set("")
	case a.work.scope.Peek() != nil && !a.c.FocusTakesText():
		a.clearScope()
	}
}

func (a *App) editLyrics() {
	if a.active.Peek() == 0 {
		a.pickLyrics()
	} else {
		a.openDesk(a.current.Peek())
	}
}

func (a *App) showDrafts() {
	if a.dirty.PeekLen() > 0 {
		a.clearScope()
		a.search.Set("")
		a.filter.Set("dirty")
	}
}

func (a *App) batchShortcut(online bool) {
	if a.querying.Peek() || a.ids.Peek().Len() == 0 || !a.canWrite() {
		return
	}
	if ui.Untrack(a.numChecked) == 0 {
		a.multi.Set(true)
		a.openResults()
		return
	}
	if online {
		a.batchMatch(match.All)
	} else {
		a.batchEdit()
	}
}

func focusSearch(input *ui.TextInputElement, query *ui.Signal[string]) {
	if input != nil && input.Valid() {
		input.Focus()
		input.SetTextSelection(0, utf8.RuneCountInString(query.Peek()))
	}
}

// Bind only tabs actually shown by this editor, in their visual order.
func editorTabStrip(items []scopeChoice, active func() string, set func(string), width float32) {
	selectTab := func(i int) {
		if ui.Untrack(active) != items[i].id {
			set(items[i].id)
		}
	}
	cycle := func(delta int) {
		for i, item := range items {
			if item.id == ui.Untrack(active) {
				selectTab((i + delta + len(items)) % len(items))
				return
			}
		}
	}
	for i := range items {
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { selectTab(i) })
	}
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() { cycle(1) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { cycle(-1) })
	tabStrip(items, active, set, width)
}

// Only bind preview or reversible actions. In particular, the same chord
// must never advance from a preview to a file write on key repeat.
func dialogSubmit(run func(), disabled func() bool) {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if !c.ShortcutRepeated() && (disabled == nil || !ui.Untrack(disabled)) {
			run()
		}
	})
}

func dialogAction(icon, title string, run func(), disabled func() bool) ui.Element {
	dialogSubmit(run, disabled)
	b := action(icon, title, primary, run).Tooltip(title + keyText("  ·  Ctrl+Enter"))
	if disabled != nil {
		b.Disabled(disabled)
	}
	return b
}

// Move through the visible results, including any expanded sources.
func candidateKeys(n int, current func() int, choose func(int)) {
	step := func(delta int) {
		i := current()
		if i < 0 {
			i = 0
		} else {
			i += delta
		}
		if i >= 0 && i < n {
			choose(i)
		}
	}
	ui.Shortcut(ui.Alt, ui.KeyUp, func() { step(-1) })
	ui.Shortcut(ui.Alt, ui.KeyDown, func() { step(1) })
}

func (d *lyricDesk) deskKeys() []keyGroup {
	step := func(delta int) { d.follow.Set(false); d.selectRow(d.current.Peek()+delta, true, true) }
	edit := []hotkey{
		{"导入原文", ui.Cmd, ui.KeyO, func() { d.choose(lyrics.Main, "") }},
		{"编辑歌词源文", ui.Cmd, ui.KeyE, func() { d.sourceOpen.Set(true) }},
		{"查找歌词", ui.Cmd, ui.KeyF, func() { focusSearch(d.searchInput, d.search) }},
		{"替换歌词", rulesModifiers(), ui.KeyH, func() { d.replace.Set(true) }},
		{"下一个匹配行", 0, ui.KeyF3, func() { d.find(1) }},
		{"上一个匹配行", ui.Shift, ui.KeyF3, func() { d.find(-1) }},
		{"撤销", ui.Cmd, ui.KeyZ, func() { d.history(false) }},
		{"重做", ui.Cmd, ui.KeyY, func() { d.history(true) }},
		{"重做", ui.Cmd | ui.Shift, ui.KeyZ, func() { d.history(true) }},
		{"取消拖动、清除查找或返回", 0, ui.KeyEscape, func() {
			if d.search.Peek() != "" {
				d.search.Set("")
			} else {
				d.back()
			}
		}},
	}
	if d.file != nil {
		edit = append(edit, hotkey{"另存歌词", ui.Cmd, ui.KeyS, d.saveSeparate},
			hotkey{"选择试听文件", ui.Cmd | ui.Shift, ui.KeyO, d.chooseAudio})
	} else {
		if d.main() {
			edit = append(edit, hotkey{"联网补全歌词", ui.Cmd, matchKey(), func() { d.a.startMatch(match.OnlyLyrics) }})
		}
		edit = append(edit, hotkey{"应用到歌曲草稿", ui.Cmd, ui.KeyEnter, func() { d.apply(false) }},
			hotkey{"保存当前歌曲", ui.Cmd, ui.KeyS, func() { d.apply(true) }})
	}
	return []keyGroup{
		{"歌词编辑", edit},
		{"试听与打轴", []hotkey{
			{"定位当前歌词行", 0, ui.KeyF6, d.focusRow},
			{"上一行", ui.Cmd, ui.KeyUp, func() { step(-1) }},
			{"下一行", ui.Cmd, ui.KeyDown, func() { step(1) }},
			{"跳到当前行", ui.Cmd, ui.KeyJ, d.jumpToRow},
			{"循环当前行", ui.Cmd, ui.KeyL, d.toggleLoop},
			{"打轴并前进", ui.Cmd, ui.KeyT, func() { d.stamp(false) }},
			{"标记本行结束", ui.Cmd | ui.Shift, ui.KeyT, func() { d.stamp(true) }},
			{"当前行或字提前 10 ms", ui.Alt, ui.KeyLeft, func() { d.nudge(-10, true) }},
			{"当前行或字推迟 10 ms", ui.Alt, ui.KeyRight, func() { d.nudge(10, true) }},
			{"调整多行时间", ui.Cmd | ui.Shift, ui.KeyJ, func() { d.adjust.Set(true) }},
		}},
	}
}
