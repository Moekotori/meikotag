package uiapp

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	ui.DialogFor(a.organizer, a.organizeDialog)
	ui.DialogFor(a.plan, a.planDialog)
	ui.Dialog(a.openEcho, a.echoPicker)
	ui.DialogFor(a.popMatch, a.matching)
	ui.DialogFor(a.batch, a.batchDialog)
	ui.DialogFor(a.report, a.jobDialog)
	ui.DialogFor(a.tableReview, a.tableDialog)
	ui.DialogFor(a.timeEdit, a.offsetDialog)
	ui.DialogFor(a.conflict, a.conflictDialog)
	ui.Dialog(a.settings, a.settingsDialog)
	ui.Dialog(a.help, a.shortcuts)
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
func (a *App) savePrefs() {
	v := a.appearance
	if v.pending != nil {
		v.pending()
		v.pending = nil
	}
	seq := a.prefSeq.Add(1)
	settings := map[string]string{
		"qq": strconv.FormatBool(a.qq.Peek()), "amll": strconv.FormatBool(a.amll.Peek()), "smart": strconv.FormatBool(a.smart.Peek()),
		"backup": strconv.FormatBool(a.backup.Peek()), "auto": strconv.FormatBool(a.auto.Peek()),
		"parallel": strconv.Itoa(a.parallel.Peek()), "emptyOnly": strconv.FormatBool(a.emptyOnly.Peek()), "threshold": strconv.Itoa(a.threshold.Peek()), "theme": v.mode.Peek(),
		"themePreset": v.preset.Peek().id, "themeAccent": hexColor(v.accent.Peek()), "wallpaper": v.wall.encode(),
		"preferPinyin": strconv.FormatBool(a.pinyin.Peek()), "reduceMotion": strconv.FormatBool(a.reduceMotion.Peek()),
	}
	a.prefWrites.Add(1)
	go func() {
		defer a.prefWrites.Done()
		a.prefLock.Lock()
		defer a.prefLock.Unlock()
		if seq != a.prefSeq.Load() {
			return
		}
		if err := a.db.SetPreferences(settings); err != nil && a.ctx.Err() == nil {
			a.c.Post(func() { a.notice(err) })
		}
	}()
}
func (a *App) settingsDialog(panel ui.Element) {
	compact := func() bool { return a.c.Size().Get().Height < 740 }
	appearanceOpen := ui.NewSignal(false)
	panel.Style(s.Width(528), s.Height(652), s.MaxWidth(s.Percent(96)), s.When(appearanceOpen, s.Width(874), s.Height(688)), s.MaxHeight(s.Percent(92)), s.Gap(14), s.Padding(21, 21, 18, 21), s.Radius(11), s.When(compact, s.Gap(8), s.Padding(15, 21)), enter)
	ui.Show(appearanceOpen, func() { a.appearancePage(func() { appearanceOpen.Set(false) }) }, func() {
		dialogTitle("settings", "偏好设置", func() { a.settings.Set(false) })
		ui.ScrollView().Style(grow, s.Gap(13), s.Padding(0, 10, 8, 1), s.When(compact, s.Gap(8))).Children(func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				action("image", "主题与背景", gentle, func() { appearanceOpen.Set(true) }).Style(smallStyle)
				ui.Spacer()
				a.modePicker()
			})
			ui.Box().Style(rule)
			ui.Checkbox(a.reduceMotion, "减少动态效果").OnChange(func() { a.syncMotion(); a.savePrefs() }).Tooltip("关闭时跟随系统动画设置")
			if supportsPinyin {
				ui.Row().Style(s.Gap(10)).Children(func() {
					ui.Checkbox(a.pinyin, "中文输入优先使用微软拼音").OnChange(a.savePrefs).Tooltip("按 Win + 空格切换输入法")
					ui.Spacer()
					ui.Text("重启后生效").Style(caption)
				})
			}
			ui.Box().Style(rule)
			ui.Row().Style(s.Gap(12)).Children(func() { ui.Text("联网补全").Style(subhead); ui.Spacer(); a.parallelPicker() })
			ui.Checkbox(a.qq, "同时查询 QQ 音乐").OnChange(a.savePrefs)
			ui.Checkbox(a.amll, "按歌曲编号查询 AMLL 逐字歌词").OnChange(a.savePrefs)
			ui.Checkbox(a.smart, "结果太少时简化关键词补搜").OnChange(a.savePrefs).Tooltip("用简化后的曲名、专辑和艺术家补搜")
			ui.Checkbox(a.emptyOnly, "默认只勾选空字段").OnChange(a.savePrefs)
			ui.Checkbox(a.auto, "匹配结果明确时自动填入草稿").OnChange(a.savePrefs).Tooltip("达到下方匹配度且没有冲突时生效。保存后才写入文件。")
			ui.Row().Style(s.Gap(15)).Children(func() {
				ui.Text("自动填入和批量补全的最低匹配度").Style(label)
				ui.Spacer()
				value := ui.NewSignal(strconv.Itoa(a.threshold.Peek()))
				ui.SelectNamed(value, []string{"90", "91", "92", "93", "94", "95", "96", "97", "98", "99", "100"}, func(v string) string { return v + "%" }).
					OnChange(func() { n, _ := strconv.Atoi(value.Peek()); a.threshold.Set(n); a.savePrefs() }).Style(s.Width(112))
			})
			ui.Text("补全和整专搜索不会上传音频或本地路径。查询 AMLL 时会向 GitHub 发送歌曲编号。").Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(muted))
			ui.Box().Style(rule)
			ui.Checkbox(a.backup, "保存前备份原文件").OnChange(a.savePrefs)
			ui.Text(func() string {
				if !a.backup.Get() {
					return "备份已关闭。保存后无法从「文件」页恢复这一版。"
				}
				return "备份在同目录的 .meikotag-backups 中，可从「文件」页恢复。"
			}).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(muted), s.When(func() bool { return !a.backup.Get() }, s.TextColor(amber)))
		})
	})
	ui.Row().Style(s.Gap(10), before, s.Padding(13, 0, 0, 0), s.NoShrink(true)).Children(func() {
		ui.Show(appearanceOpen, func() {
			dot(cobalt, 10)
			ui.Text(func() string { return "当前主题 · " + a.appearance.preset.Get().name }).Style(caption)
		}, func() { ui.Text(Name + "  " + Version).Style(caption) })
		ui.Spacer()
		action("", "完成", primary, func() { a.settings.Set(false) })
	})
}
func (a *App) shortcuts(panel ui.Element) {
	keys := [][2]string{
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
