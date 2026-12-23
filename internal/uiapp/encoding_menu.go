package uiapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/charset"
)

// Keep the common names visible even when a source labels the same page
// with an older Windows number.
func encodingMenu(m *ui.Menu, choose func(string)) {
	for _, group := range charset.Groups() {
		if len(group.Names) == 0 {
			continue
		}
		m.Submenu(group.Title, func(sub *ui.Menu) {
			for _, name := range group.Names {
				entry := sub.Item(name)
				switch name {
				case "GBK":
					entry.Subtitle("GB2312 · CP936")
				case "Big5":
					entry.Subtitle("CP950 · Big5-HKSCS")
				case "Shift JIS":
					entry.Subtitle("SJIS · CP932")
				case "EUC-KR":
					entry.Subtitle("韩文 · CP949")
				case "ISO-2022-CN":
					entry.Subtitle("GB2312 字符集")
				case "Johab":
					entry.Subtitle("韩文 · CP1361")
				}
				entry.OnClick(func() { choose(name) })
			}
		})
	}
}

func encodingField(value *ui.Signal[string], label string) {
	ui.Button("").Label(label).Style(button, grow, s.Height(34), s.Justify(s.Start), s.Padding(0, 9)).
		Menu(func(m *ui.Menu) { encodingMenu(m, func(name string) { value.Set(name) }) }).
		Children(func() {
			ui.Text(value.Get).Style(grow, s.SingleLine(true)).Tooltip(value.Get)
			icon("chevron-down", 14).Style(s.TextColor(muted))
		})
}
