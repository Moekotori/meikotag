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

// Native menus and document events arrive outside the UI's shortcut scopes.
// Keep those entry points out of the modal dialogs registered below.
func (a *App) dialogOpen() bool {
	return a.prompt.Get() != nil || a.quit.Get() || a.conflict.Get() != nil ||
		a.work.dialog.Get() != nil || a.work.pictures.Get() != nil || a.organizer.Get() != nil ||
		a.plan.Get() != nil || a.openEcho.Get() || a.echoAnalysis.Get() != nil ||
		a.popMatch.Get() != nil || a.batch.Get() != nil || a.report.Get() != nil ||
		a.tableReview.Get() != nil || a.timeEdit.Get() != nil || a.physical.Get() != nil ||
		a.help.Get() || a.practice.Get() || a.updates.open.Get()
}

func (a *App) dialogs() {
	ui.DialogFor(a.work.dialog, a.sheetDialog)
	ui.DialogFor(a.work.pictures, a.picturesDialog)
	ui.DialogFor(a.organizer, a.organizeDialog)
	ui.DialogFor(a.plan, a.planDialog)
	ui.Dialog(a.openEcho, a.echoPicker)
	ui.DialogFor(a.echoAnalysis, a.echoAnalysisDialog)
	ui.DialogFor(a.popMatch, a.matching)
	ui.DialogFor(a.batch, a.batchDialog)
	ui.DialogFor(a.report, a.jobDialog)
	ui.DialogFor(a.tableReview, a.tableDialog)
	ui.DialogFor(a.timeEdit, a.offsetDialog)
	ui.DialogFor(a.conflict, a.conflictDialog)
	ui.DialogFor(a.physical, a.physicalDialog)
	ui.Dialog(a.help, a.shortcuts)
	ui.Dialog(a.practice, a.practiceDialog)
	ui.Dialog(a.updates.open, a.aboutDialog)
	ui.DialogFor(a.prompt, func(q *question, panel ui.Element) {
		panel.Style(s.Width(445), s.Padding(24), s.Gap(16), s.Radius(16), enter)
		ui.Text(q.title).Style(title)
		ui.Text(q.detail).Style(s.TextColor(body), s.FontSize(14), s.LineHeight(1.55))
		ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
			action("", "取消", button, func() { a.prompt.Set(nil) })
			if q.chooseAlternative != nil {
				action("", q.alternative, button, func() { a.prompt.Set(nil); q.chooseAlternative() })
			}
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
func (a *App) parallelPicker() {
	v := ui.NewSignal(strconv.Itoa(a.parallel.Peek()))
	options := make([]string, maxParallel)
	for i := range options {
		options[i] = strconv.Itoa(i + 1)
	}
	ui.SelectNamed(v, options, func(v string) string { return v + " 首" }).Label("并发补全数量").Tooltip("同时匹配的歌曲数。各来源单独限速，保存时逐首校验。").OnChange(func() { n, _ := strconv.Atoi(v.Peek()); a.parallel.Set(n); a.savePrefs() }).Style(s.Width(93))
}
