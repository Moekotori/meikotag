package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openSettings()   { a.page.Set(settingsPage) }
func (a *App) finishSettings() { a.page.Set(workspacePage) }

func (a *App) settingsPage() {
	back := func() {
		if a.page.Peek() == settingsPage {
			a.finishSettings()
		} else {
			a.openSettings()
		}
	}
	ui.Shortcut(0, ui.KeyEscape, back)
	ui.Shortcut(ui.Alt, ui.KeyLeft, back)
	compact := func() bool { return a.c.Size().Get().Height < 740 }
	ui.Column().Style(grow, a.wallFill(wallPage, paper), s.Align(s.Center), s.Padding(32, 36), s.When(compact, s.Padding(16, 24))).Children(func() {
		ui.Column().Style(grow, s.Width(s.Fill), s.MaxWidth(1080), s.Gap(24), s.When(compact, s.Gap(14))).Children(func() {
			ui.DynamicOn(a.page.Get, func(page appPage) {
				switch page {
				case appearancePage:
					a.appearancePage(a.openSettings)
				case aboutPage:
					action("arrow-left", "返回偏好设置", ghost, a.openSettings).Style(s.AlignSelf(s.Start))
					ui.ScrollView().Style(grow, s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.MaxWidth(620), s.Padding(12), s.Gap(22)).Children(func() {
							a.aboutContent(false)
						})
					})
				case settingsPage:
					a.settingsOverview(compact)
				}
			})
		})
	})
}

func (a *App) settingsOverview(compact func() bool) {
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		tool("arrow-left", "返回", a.finishSettings)
		ui.Text("偏好设置").Style(title, s.FontSize(24))
		ui.Spacer()
		action("", "关于 MeikoTag", ghost, func() { a.page.Set(aboutPage) }).Style(s.TextColor(blue))
	})
	column := s.Of(grow, s.Basis(0), s.Gap(30), s.When(compact, s.Gap(20)))
	section := func(glyph, name string, controls func()) {
		ui.Column().Style(s.NoShrink(true), s.Gap(17), s.When(compact, s.Gap(9))).Children(func() {
			ui.Row().Style(s.Gap(9), rowline, s.Padding(0, 0, 12, 0)).Children(func() {
				icon(glyph, 18).Style(s.TextColor(blue))
				ui.Text(name).Style(subhead, s.FontSize(17))
			})
			controls()
		})
	}
	ui.ScrollView().Style(grow, s.Padding(2, 12, 12, 4)).Children(func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(56), s.When(compact, s.Gap(36))).Children(func() {
			ui.Column().Style(column).Children(func() {
				section("image", "外观", a.appearanceSettings)
				section("sliders-horizontal", "常规", a.generalSettings)
			})
			ui.Column().Style(column).Children(func() {
				section("cloud-download", "联网补全", a.matchSettings)
				section("save", "保存与备份", a.backupSettings)
			})
		})
	})
}

func (a *App) appearanceSettings() {
	ui.Row().Style(s.Gap(6)).Children(func() {
		ui.Text("显示模式").Style(label)
		ui.Spacer()
		a.modePicker()
	})
	ui.Button("").Label("主题与背景").OnClick(func() { a.page.Set(appearancePage) }).
		Style(button, s.Height(80), s.Gap(14), s.Justify(s.Start), s.BorderColor(line)).Children(func() {
		ui.DynamicOn(a.appearance.preset.Get, func(p *preset) {
			ui.Box().Style(s.Width(88), s.Height(52), s.Radius(5), s.Overflow(s.Clip), border).Draw(a.appearance.sample(p))
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text("主题与背景").Style(subhead)
				ui.Text(p.name).Style(caption)
			})
		})
		icon("chevron-right", 17).Style(s.TextColor(muted))
	})
	ui.Checkbox(a.reduceMotion, "减少动态效果").OnChange(func() { a.syncMotion(); a.savePrefs() }).Tooltip("关闭时跟随系统动画设置")
}

func (a *App) generalSettings() {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text("编辑模式").Style(label)
			ui.Text("F4").Style(caption).Tooltip("在曲库中切换编辑模式")
			ui.Spacer()
			modes := ui.Segmented(a.mode, "简单", "进阶")
			modes.Label("编辑模式").Style(s.Height(32))
			for i := range 2 {
				modes.Choice(i).Style(s.Width(64), s.Cursor(s.CursorPointer), s.FontSize(13),
					s.TextColor(muted), s.Checked(s.TextColor(blue), s.FontWeight(s.Semibold)), wash)
			}
		})
		ui.Text("简单模式显示曲名、艺术家和专辑。\n进阶模式增加音轨号、发行日期、扩展标签和「整理与导出」。").
			Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(muted))
	})
	ui.Checkbox(a.hideEcho, "屏蔽 ECHO 相关内容").OnChange(a.echoVisibilityChanged).
		Tooltip("隐藏推荐和曲库联动，保留已导入的歌曲和写入冲突检查。任务结束后可切换。").
		Disabled(func() bool { return a.scanning.Get() || a.writing.Get() })
	if a.updates.workshop {
		ui.Text(workshopUpdateNotice).Style(label)
	} else {
		ui.Checkbox(a.updates.auto, "启动时自动检查 GitHub 更新").OnChange(a.autoUpdateChanged)
		a.autoInstallChoice()
		a.downloadSource()
	}
	if supportsPinyin {
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Checkbox(a.pinyin, "中文输入优先使用微软拼音").OnChange(a.savePrefs).Tooltip("按 Win + 空格切换输入法")
			ui.Spacer()
			ui.Text("重启后生效").Style(caption)
		})
	}
}

func (a *App) matchSettings() {
	ui.Row().Style(s.Gap(12)).Children(func() { ui.Text("同时匹配").Style(label); ui.Spacer(); a.parallelPicker() })
	ui.Checkbox(a.qq, "同时查询 QQ 音乐").OnChange(a.savePrefs)
	ui.Checkbox(a.amll, "按歌曲编号查询 AMLL 逐字歌词").OnChange(a.savePrefs)
	ui.Checkbox(a.smart, "结果太少时简化关键词补搜").OnChange(a.savePrefs).Tooltip("用简化后的曲名、专辑和艺术家补搜")
	ui.Checkbox(a.emptyOnly, "默认只勾选空字段").OnChange(func() {
		a.choices.EditEmpty, a.choices.BatchEmpty = nil, nil
		a.savePrefs()
	})
	ui.Checkbox(a.auto, "匹配结果明确时自动填入草稿").OnChange(a.savePrefs).Tooltip("达到下方匹配度且没有冲突时生效。保存后才写入文件。")
	a.thresholdRow()
	ui.Text("单曲自动填入和批量补全共用此分数。低于最低分或版本有冲突时，由你手选。").Style(caption, s.LineHeight(1.45))
	ui.Text("补全不上传音频或路径。AMLL 查询会向 GitHub 发送歌曲编号。").Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(muted))
}

func (a *App) backupSettings() {
	ui.Checkbox(a.backup, "保存前保留上一版").OnChange(a.savePrefs)
	ui.Text(func() string {
		if !a.backup.Get() {
			return "备份已关闭。保存后无法从「文件」页恢复这一版。"
		}
		return "备份保存在同目录的 .meikotag-backups 中，可从「文件」页恢复音频或独立标签。"
	}).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(muted), s.When(func() bool { return !a.backup.Get() }, s.TextColor(amber)))
}
