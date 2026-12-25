package uiapp

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var macSearchKeys = strings.NewReplacer("command", "⌘", "cmd", "⌘", "option", "⌥", "alt", "⌥", "ctrl", "⌃", "shift", "⇧", "+", "")

type keyHint struct{ name, keys string }
type hintGroup struct {
	title string
	rows  []keyHint
}

func (a *App) keyHints() []hintGroup {
	d := a.studio.Peek()
	var hints []hintGroup
	for _, group := range a.workspaceKeys(d) {
		h := hintGroup{title: group.name}
		for _, k := range group.keys {
			if a.quickKeyDisabled(k) {
				continue
			}
			label := ui.ShortcutText(k.mods, k.key)
			if n := len(h.rows); n > 0 && h.rows[n-1].name == k.name {
				h.rows[n-1].keys += " / " + label
			} else {
				h.rows = append(h.rows, keyHint{k.name, label})
			}
		}
		hints = append(hints, h)
	}
	hints = append(hints, hintGroup{"编辑页", []keyHint{
		{"按可见顺序切换页签", keyText("Ctrl+数字键")},
		{"下一页签 / 上一页签", keyText("Ctrl+Tab / Ctrl+Shift+Tab")},
	}})
	if d == nil {
		hints = append(hints, hintGroup{"曲目列表", []keyHint{
			{"从搜索框进入结果", "Enter / ↓"},
			{"移动当前行", "↑ / ↓ / Home / End"},
			{"翻页", "PageUp / PageDown"},
			{"勾选当前曲目", ui.ShortcutText(checkModifiers(), ui.KeySpace)},
			{"连续选择", "Shift+↑ / ↓"},
			{"增选或连选曲目", keyText("Ctrl / Shift + 点击")},
			{"编辑曲名", "F2"},
			{"暂存并切换可编辑列", "Tab / Shift+Tab"},
			{"暂存并切换歌曲", "↑ / ↓"},
			{"暂存 / 取消单元格编辑", "Enter / Esc"},
			{"打开行菜单", "Shift+F10"},
			{"从曲库移除（需确认）", "Delete"},
		}}, hintGroup{"歌曲与批量窗口", []keyHint{
			{"查看更改", keyText("Ctrl+D")},
			{"在歌词中打轴", keyText("Ctrl+T")},
			{"筛选、应用布局、预览或暂存", keyText("Ctrl+Enter")},
		}})
	} else {
		hints = append(hints, hintGroup{"歌词控件", []keyHint{
			{"查找框内下一个 / 上一个", "Enter / Shift+Enter"},
			{"时间轴微调 10 ms", "← / →"},
			{"时间轴微调 100 ms", "Shift+← / →"},
			{"载入、替换或应用偏移", keyText("Ctrl+Enter")},
		}})
	}
	if d == nil || d.file == nil && d.main() {
		hints = append(hints, hintGroup{"匹配窗口", []keyHint{
			{"选中搜索词", keyText("Ctrl+F")},
			{"重新搜索", "Enter"},
			{"切换候选", keyText("Alt+↑ / ↓")},
			{"应用所选或整专配对", keyText("Ctrl+Enter")},
		}})
	}
	return hints
}

func (a *App) shortcuts(panel ui.Element) {
	groups := a.keyHints()
	panel.Style(s.Width(530), s.MaxWidth(s.Percent(94)), s.Height(760), s.MaxHeight(s.Percent(92)), s.Padding(21), s.Gap(12), s.Radius(12), enter)
	dialogTitle("keyboard", "快捷键", func() { a.help.Set(false) })
	query := ui.NewSignal("")
	ui.TextInput(query).AutoFocus().Label("搜索快捷键").Placeholder(keyText("输入操作名称或按键，如 保存、Ctrl+S")).Style(fieldStyle)
	ui.DynamicOn(query.Get, func(q string) {
		q = strings.ToLower(strings.ReplaceAll(q, " ", ""))
		if ui.Cmd == ui.Super {
			q = macSearchKeys.Replace(q)
			q = strings.ReplaceAll(q, "⌘⇧", "⇧⌘")
			q = strings.ReplaceAll(q, "⌘⌥", "⌥⌘")
		}
		ui.ScrollView().Style(grow, s.Padding(0, 10, 0, 1)).Children(func() {
			found := false
			for _, group := range groups {
				shown := false
				for _, row := range group.rows {
					if q != "" && !strings.Contains(strings.ToLower(strings.ReplaceAll(group.title+row.name+row.keys, " ", "")), q) {
						continue
					}
					if !shown {
						ui.Text(group.title).Style(subhead, s.TextColor(blue), s.Margin(10, 0, 4, 0))
						shown, found = true, true
					}
					ui.Row().Style(s.Height(32), s.NoShrink(true)).Children(func() {
						ui.Text(row.name).Style(label)
						ui.Spacer()
						tag(row.keys, body, soft)
					})
				}
			}
			if !found {
				ui.Text("当前页面没有匹配的快捷键").Style(caption, s.Margin(16, 0))
			}
		})
	})
}
