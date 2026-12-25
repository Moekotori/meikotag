package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) showTips() bool { return !a.advanced() && !a.hideTips.Get() }

func (a *App) openPractice() { a.practice.Set(true) }

func (a *App) dismissTipsButton() {
	tool("x", "隐藏新手提示", func() { a.hideTips.Set(true) }).Style(s.Width(25), s.Height(25), s.TextColor(muted)).
		Tooltip("隐藏新手提示，可从「使用指南」重新开启")
}

// Keep the guidance outside the timed lyric rows and their controls.
func (a *App) studioHint() {
	ui.Show(a.showTips, func() {
		vline(14)
		ui.Text(func() string {
			d := a.studio.Get()
			if d == nil {
				return ""
			}
			if d.file != nil {
				return keyText("左侧选行，右侧编辑，Ctrl+S 另存为新文件。")
			}
			return keyText("Ctrl+Enter 应用到草稿，Ctrl+S 保存当前歌曲。")
		}).Style(caption, s.TextColor(body))
		a.dismissTipsButton()
	})
}

func (a *App) practiceInvite() {
	ui.Row().Style(s.Gap(6), s.Margin(5, 0, 0, 0), s.NoShrink(true)).Children(func() {
		action("mouse-pointer-click", "用示例练习", ghost, a.openPractice).
			Style(s.Height(32), s.Padding(0, 12), s.TextColor(blue))
		ui.Text("不用准备音乐文件").Style(caption, grow)
		action("", "跳过引导", ghost, func() { a.hideTips.Set(true) }).
			Style(smallStyle, s.TextColor(muted)).Tooltip("可从「使用指南」重新开启")
	})
}

// Keep a single line inside the inspector. It changes with the task,
// without remounting the editor, moving the list or taking input focus.
func (a *App) firstEditHint(e *editor) {
	if e.stale {
		return
	}
	ui.Show(func() bool {
		return a.showTips() && !e.lyricsOnly && a.tab.Get() == "tags"
	}, func() {
		dirty := func() bool { return a.dirty.Has(e.record.ID) }
		message := func() string {
			switch {
			case a.choosing():
				if a.numChecked() == 0 {
					return keyText("Ctrl+空格 勾选，Ctrl+A 全选。")
				}
				return "这里改当前歌曲，多首请用「批量编辑」。"
			case dirty() && a.scanning.Get():
				return "扫描结束后就能保存。"
			case dirty():
				return keyText("Ctrl+Z 撤销上一步，Ctrl+D 查看更改。")
			default:
				return "按 Tab 切换字段。"
			}
		}
		ui.Row().Style(s.Height(36), s.Gap(6), s.NoShrink(true), s.Padding(0, 12, 0, 18), s.Background(mist), rowline).Children(func() {
			icon("mouse-pointer-click", 15).Style(s.TextColor(blue))
			ui.Text(message).Style(caption, grow, s.TextColor(body)).Tooltip(message)
			ui.Show(func() bool { return !dirty() && !a.choosing() }, func() {
				action("", "看示例", ghost, a.openPractice).Style(smallStyle, s.TextColor(blue))
			})
			a.dismissTipsButton()
		})
	})
}
