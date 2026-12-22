package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strconv"
)

func dialogTitle(ico, text string, dismiss func()) {
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		icon(ico, 22).Style(s.TextColor(blue))
		ui.Text(text).Style(title)
		ui.Spacer()
		tool("x", "关闭", dismiss)
	})
}
func (a *App) dialogs() {
	ui.DialogFor(a.work.dialog, a.sheetDialog)
	ui.DialogFor(a.work.pictures, a.picturesDialog)
	ui.DialogFor(a.organizer, a.organizeDialog)
	ui.DialogFor(a.plan, a.planDialog)
	ui.Dialog(a.openEcho, a.echoPicker)
	ui.DialogFor(a.popMatch, a.matching)
	ui.DialogFor(a.batch, a.batchDialog)
	ui.DialogFor(a.report, a.jobDialog)
	ui.DialogFor(a.tableReview, a.tableDialog)
	ui.DialogFor(a.timeEdit, a.offsetDialog)
	ui.DialogFor(a.conflict, a.conflictDialog)
	ui.Dialog(a.help, a.shortcuts)
	ui.Dialog(a.updates.open, a.aboutDialog)
	ui.DialogFor(a.prompt, func(q *question, panel ui.Element) {
		panel.Style(s.Width(445), s.Padding(24), s.Gap(16), s.Radius(16), enter)
		ui.Text(q.title).Style(title)
		ui.Text(q.detail).Style(s.TextColor(body), s.FontSize(14), s.LineHeight(1.55))
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			action("", "取消", button, func() { a.prompt.Set(nil) })
			action("", q.confirm, primary, func() { a.prompt.Set(nil); q.run() })
		})
	})
	ui.AlertDialog(a.quit, "还有未保存的草稿", "可保留在本机，下次打开后继续。音乐文件不会被修改。",
		ui.AlertButton{Label: "保留并退出", OnClick: func() { a.finishEdits(false) }},
		ui.AlertButton{Label: "放弃并退出", Destructive: true, OnClick: func() {
			a.finishEdits(true)
		}},
		ui.AlertButton{Label: "继续编辑"})
}
func (a *App) shortcuts(panel ui.Element) {
	keys := [][2]string{
		{"组合筛选", "Ctrl + Shift + F"}, {"批量规则", "Ctrl + H"}, {"自定义列", "Ctrl + Shift + C"},
		{"添加音乐", "Ctrl + O"}, {"添加文件夹", "Ctrl + Shift + O"}, {"搜索曲库", "Ctrl + F"},
		{"进入搜索结果", "Enter / ↓"}, {"勾选全部结果", "Ctrl + A"}, {"增选或连选曲目", "Ctrl / Shift + 点击"},
		{"勾选列表当前曲目", "Ctrl + Space"}, {"退出多选或清空搜索", "Esc"},
		{"保存当前文件", "Ctrl + S"}, {"保存全部草稿", "Ctrl + Shift + S"},
		{"撤销或重做草稿", "Ctrl + Z / Y"}, {"粘贴曲目表", "Ctrl + I"}, {"整专匹配", "Ctrl + Shift + M"},
		{"联网补全", "Ctrl + M"}, {"详细编辑歌词", "Ctrl + L"}, {"独立打开歌词", "Ctrl + Shift + L"},
		{"试听或暂停", "Space"}, {"上一首或下一首", "Alt + ↑ / ↓"}, {"重新读取当前文件", "F5"},
	}
	if d := a.studio.Peek(); d != nil {
		keys = [][2]string{
			{"导入原文", "Ctrl + O"}, {"查找歌词", "Ctrl + F"}, {"替换歌词", "Ctrl + H"},
			{"下一个或上一个匹配行", "F3 / Shift + F3"},
			{"上一行或下一行", "Ctrl + ↑ / ↓"}, {"逐行或逐字打轴并前进", "Ctrl + T"},
			{"当前行或字首微调 10 ms", "Alt + ← / →"}, {"时间轴上微调 100 ms", "Shift + ← / →"},
			{"标记本行结束", "Ctrl + Shift + T"}, {"试听或暂停", "Space"},
			{"撤销或重做", "Ctrl + Z / Y"},
		}
		if d.file != nil {
			keys = append(keys, [2]string{"另存歌词", "Ctrl + S"})
		} else {
			if d.main() {
				keys = append(keys, [2]string{"联网补全歌词", "Ctrl + M"})
			}
			keys = append(keys, [2]string{"应用到歌曲草稿", "Ctrl + Enter"}, [2]string{"保存当前歌曲", "Ctrl + S"})
		}
		keys = append(keys, [2]string{"取消拖动、清除查找或返回", "Esc"})
	}
	panel.Style(s.Width(460), s.Height(93+len(keys)*32), s.MaxHeight(s.Percent(92)), s.Padding(21), s.Gap(13), s.Radius(11), enter)
	dialogTitle("keyboard", "快捷键", func() { a.help.Set(false) })
	ui.ScrollView().Style(grow, s.Padding(0, 9, 0, 1)).Children(func() {
		for _, pair := range keys {
			ui.Row().Style(s.Height(32), s.NoShrink(true)).Children(func() { ui.Text(pair[0]).Style(label); ui.Spacer(); tag(pair[1], body, soft) })
		}
	})
}
func (a *App) parallelPicker() {
	ui.Text("并发").Style(caption)
	v := ui.NewSignal(strconv.Itoa(a.parallel.Peek()))
	ui.SelectNamed(v, []string{"1", "2", "3", "4", "5", "6", "7", "8"}, func(v string) string { return v + " 首" }).Label("并发补全数量").Tooltip("同时匹配的歌曲数。各来源单独限速，保存时逐首校验。").OnChange(func() { n, _ := strconv.Atoi(v.Peek()); a.parallel.Set(n); a.savePrefs() }).Style(s.Width(93))
}
