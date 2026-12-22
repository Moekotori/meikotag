package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Each step follows the real workspace. The guide never performs an online
// search or a write on its own and can be reopened without resetting work.
func (a *App) guideBar() {
	done := func() { a.guide.Set(false); a.savePrefs() }
	ui.Show(func() bool { return a.guide.Get() && !a.loading.Get() && a.studio.Get() == nil }, func() {
		ui.Row().Style(s.Height(43), s.Padding(0, 17), s.Gap(12), s.Background(tint), s.NoShrink(true), appear).Children(func() {
			ui.DynamicOn(func() int {
				switch {
				case a.dirty.Len() > 0:
					return 4
				case a.counts.Get().All == 0:
					return 1
				case a.numChecked() == 0 && a.ids.Get().Len() > 1:
					return 2
				default:
					return 3
				}
			}, func(step int) {
				ui.Text("入门  "+count(step)+" / 4").Style(subhead, s.TextColor(blue))
				switch step {
				case 1:
					ui.Text("先添加一张专辑，或把文件夹拖到窗口中。").Style(label, grow)
					action("folder-plus", "选择文件夹", gentle, func() { a.pick(true) }).Style(smallStyle)
				case 2:
					ui.Text("勾选想整理的歌曲。可以先搜索，再全选结果。").Style(label, grow)
					action("check-check", "全选当前结果", gentle, a.toggleAll).Style(smallStyle).Disabled(a.querying.Get)
				case 3:
					ui.Text("粘贴曲目表或搜索整张专辑，核对差异后暂存。").Style(label, grow)
					action("table-2", "粘贴曲目表", gentle, func() { a.organize(pasteMode) }).Style(smallStyle)
					action("album", "整专匹配", gentle, func() { a.organize(albumMode) }).Style(smallStyle)
				case 4:
					ui.Text("修改已进入草稿。按 Ctrl+Z 撤销，核对后再保存。").Style(label, grow)
					action("pen-line", "查看未保存", gentle, func() { a.search.Set(""); a.filter.Set("dirty") }).Style(smallStyle)
					action("check-check", "完成引导", ghost, done).Style(smallStyle)
				}
			})
			tool("x", "跳过入门引导", done)
		})
	})
}
