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
				return "在左侧选一行，右侧修改，改好后点「另存为」。"
			}
			return "改好后点「应用到草稿」，再回到歌曲保存。"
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
func (a *App) firstEditHint(e *editor, review *ui.Signal[bool]) {
	if e.stale {
		return
	}
	ui.Show(func() bool {
		if !a.showTips() {
			return false
		}
		tab := a.tab.Get()
		return tab == "lyrics" || !e.lyricsOnly && (tab == "tags" || tab == "cover")
	}, func() {
		dirty := func() bool { return a.dirty.Has(e.record.ID) }
		message := func() string {
			switch {
			case a.writing.Get():
				return "处理完成前，请保持文件可用。"
			case a.choosing():
				if a.numChecked() == 0 {
					return "先勾选列表中的歌曲，再点「批量编辑」。"
				}
				return "点「批量编辑」填共同信息，再预览差异。"
			case dirty():
				if a.scanning.Get() {
					return "扫描结束后就能保存。"
				}
				if !a.backup.Get() {
					return "备份已关闭，请先核对再保存。"
				}
				return "确认后点右下角「保存标签」。"
			case a.tab.Get() == "lyrics":
				return "直接粘贴歌词，或点「导入」选择歌词文件。"
			case a.tab.Get() == "cover":
				return "点封面选图，也可以直接拖入图片。"
			default:
				return "点下方曲名就能改，其他项可以留空。"
			}
		}
		ui.Row().Style(s.Height(36), s.Gap(6), s.NoShrink(true), s.Padding(0, 12, 0, 18), s.Background(mist), rowline).Children(func() {
			icon("mouse-pointer-click", 15).Style(s.TextColor(blue))
			ui.Text(message).Style(caption, grow, s.TextColor(body)).Tooltip(message)
			ui.Show(func() bool { return dirty() && !a.choosing() }, func() {
				action("", "核对修改", ghost, func() { review.Set(true) }).Style(smallStyle, s.TextColor(blue))
			}, func() {
				ui.Show(func() bool { return a.tab.Get() == "tags" && !a.choosing() }, func() {
					action("", "看示例", ghost, a.openPractice).Style(smallStyle, s.TextColor(blue))
				})
			})
			a.dismissTipsButton()
		})
	})
}
