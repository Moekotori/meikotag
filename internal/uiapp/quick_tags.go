package uiapp

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
	"slices"
	"strings"
	"unicode/utf8"
)

const quickMode = "试听快捷标签"

type quickTag struct{ Field, Value string }
type quickTags [6]quickTag

var defaultQuickTags = quickTags{{"MOOD", "轻快"}, {"MOOD", "舒缓"}, {"GENRE", "Pop"}, {"GENRE", "Rock"}, {"TAGS", "收藏"}, {"TAGS", "待整理"}}

func (q quickTag) valid() bool {
	if q.Field != "MOOD" && q.Field != "GENRE" && q.Field != "TAGS" {
		return false
	}
	return utf8.ValidString(q.Value) && len(q.Value) <= 256 && !strings.ContainsAny(q.Value, "\x00\r\n") && strings.TrimSpace(q.Value) == q.Value
}

func (a *App) quickKeys() []hotkey {
	keys := make([]hotkey, 0, len(a.choices.Quick))
	for i, q := range a.choices.Quick {
		name := fmt.Sprintf("快捷标签 %d", i+1)
		if q.Value != "" {
			name = fieldName(q.Field) + " · " + q.Value
		}
		keys = append(keys, hotkey{name, ui.Alt, ui.Key1 + ui.Key(i), func() { a.markCurrent(i) }})
	}
	return keys
}

// Bindings outlive the dialog that edits them. Check the current value
// before a shortcut can commit an in-progress cell or open a dialog.
func (a *App) quickKeyDisabled(k hotkey) bool {
	i := int(k.key) - int(ui.Key1)
	return k.mods == ui.Alt && i >= 0 && i < len(a.choices.Quick) && a.choices.Quick[i].Value == ""
}

func (a *App) markCurrent(i int) {
	if !a.canWrite() {
		return
	}
	e := a.current.Peek()
	if e != nil && e.lyricsOnly {
		a.c.Toast("当前音游歌曲仅开放歌词补全")
		return
	}
	if e == nil || e.record.ID != a.active.Peek() || e.stale || a.querying.Peek() || a.multi.Peek() || a.player.target() != e || a.player.auditionID != 0 && a.player.auditionID != e.record.ID {
		a.c.Toast("请选择一首歌再添加快捷标签")
		return
	}
	q := a.choices.Quick[i]
	if !q.valid() || q.Value == "" {
		return
	}
	existing := e.values(q.Field)
	if slices.ContainsFunc(existing, func(v string) bool { return strings.EqualFold(strings.TrimSpace(v), q.Value) }) {
		a.c.Toast("已有标签 · " + q.Value)
		return
	}
	p := media.Patch{Tags: media.Tags{q.Field: append(slices.Clone(existing), q.Value)}}
	if err := p.Validate(); err != nil {
		a.notice(err)
		return
	}
	a.apply(e, p)
	a.c.Toast("已暂存 " + fieldName(q.Field) + " · " + q.Value + keyText("   Ctrl+Z 撤销"))
}

func (a *App) quickTagMenu(m *ui.Menu, off bool) {
	m.Submenu(quickMode, func(sub *ui.Menu) {
		for _, k := range a.quickKeys() {
			sub.Item(k.name).Shortcut(k.mods, k.key).Disabled(off || a.multi.Peek() || a.quickKeyDisabled(k)).OnClick(k.run)
		}
		sub.Separator()
		sub.Item("设置快捷标签…").Shortcut(ui.Cmd|ui.Alt, ui.KeyT).Disabled(off).OnClick(func() { a.organize(quickMode) })
	})
}

func (a *App) quickTagDialog(panel ui.Element) {
	panel.Style(s.Width(632), s.Height(537))
	ui.Text(keyText("选中单曲后按 Alt + 数字，把标签加入草稿。相同的值只添加一次。留空可停用对应按键。")).Style(caption, s.SingleLine(false), s.NoShrink(true))
	var keys, values [len(quickTags{})]*ui.Signal[string]
	ui.ScrollView().Style(grow, s.Gap(9)).Children(func() {
		for i, q := range a.choices.Quick {
			k, v := ui.NewSignal(q.Field), ui.NewSignal(q.Value)
			keys[i], values[i] = k, v
			ui.Row().Style(s.Gap(12), s.NoShrink(true), s.Height(42), s.Align(s.Center)).Children(func() {
				name := fmt.Sprintf(keyText("Alt + %d"), i+1)
				ui.Text(name).Style(label, s.Width(68))
				ui.Button("").Style(button, s.Gap(5), s.Width(128)).Label(name + " 字段").Children(func() {
					ui.Text(func() string { return fieldName(k.Get()) }).Style(grow)
					icon("chevron-down", 13)
				}).Menu(func(m *ui.Menu) {
					for _, field := range []string{"MOOD", "GENRE", "TAGS"} {
						m.Item(fieldName(field)).Radio(k.Peek() == field).OnClick(func() { k.Set(field) })
					}
				})
				ui.TextInput(v).Label(name+" 标签值").Placeholder("标签值").Style(fieldStyle, grow)
			})
		}
	})
	ui.Row().Style(s.NoShrink(true), s.Gap(9)).Children(func() {
		action("rotate-ccw", "恢复默认", ghost, func() {
			for i, q := range defaultQuickTags {
				keys[i].Set(q.Field)
				values[i].Set(q.Value)
			}
		})
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("check-check", "保存快捷标签", func() {
			var next quickTags
			for i := range next {
				q := quickTag{keys[i].Peek(), strings.TrimSpace(values[i].Peek())}
				if !q.valid() {
					a.c.Toast(fmt.Sprintf(keyText("请检查 Alt + %d，标签限单行 256 字节"), i+1))
					return
				}
				next[i] = q
			}
			a.choices.Quick = next
			a.savePrefs()
			a.organizer.Set(nil)
			a.c.Toast("快捷标签已更新")
		}, nil)
	})
}
