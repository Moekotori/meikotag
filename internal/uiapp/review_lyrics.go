package uiapp

import (
	"fmt"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type lyricComparison struct{ name, old, next string }

func lyricExcerpt(raw string) string {
	if raw == "" {
		return "空白"
	}
	var lines []string
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" {
			continue
		}
		if len(line) > 2 && line[0] == '[' && line[len(line)-1] == ']' {
			key, _, _ := strings.Cut(line[1:min(16, len(line))], ":")
			switch strings.ToLower(key) {
			case "ti", "ar", "al", "by", "offset", "re", "ve", "length", "au", "la", "language", "tool":
				continue
			}
		}
		lines = append(lines, shorten(line))
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return shorten(raw)
	}
	return strings.Join(lines, "\n")
}

func (v lyricComparison) excerpt() (string, string) {
	if v.old != "" && v.next != "" {
		return compareText(v.old, v.next)
	}
	return lyricExcerpt(v.old), lyricExcerpt(v.next)
}

// Keep the text layout and editor buffers bounded even for a single long
// JSON line. Pages share the immutable draft strings and preserve every byte.
func lyricPages(raw string) []string {
	const limit = 8192
	var pages []string
	for len(raw) > limit {
		end := limit
		if n := strings.LastIndexByte(raw[:end], '\n'); n >= limit/2 {
			end = n + 1
		} else {
			for !utf8.RuneStart(raw[end]) {
				end--
			}
		}
		pages = append(pages, raw[:end])
		raw = raw[end:]
	}
	return append(pages, raw)
}

func lyricReviewPane(name, raw string) {
	pages := lyricPages(raw)
	page := ui.NewSignal(0)
	ui.Column().Style(grow, s.Gap(8)).Children(func() {
		ui.Row().Style(s.Height(30), s.NoShrink(true), s.Gap(6)).Children(func() {
			ui.Text(name).Style(subhead, grow)
			if len(pages) > 1 {
				tool("chevron-left", name+"上一页", func() { page.Set(page.Peek() - 1) }).Disabled(func() bool { return page.Get() == 0 })
				ui.Text(func() string { return fmt.Sprintf("%d / %d", page.Get()+1, len(pages)) }).Style(caption, figures)
				tool("chevron-right", name+"下一页", func() { page.Set(page.Peek() + 1) }).Disabled(func() bool { return page.Get()+1 == len(pages) })
			}
		})
		ui.DynamicOn(page.Get, func(i int) {
			ui.TextArea(ui.NewSignal(pages[i])).ReadOnly(true).Placeholder("空白").Label(name+"全文").Style(grow, s.Width(s.Fill), s.FontSize(14), s.LineHeight(1.55), s.Padding(12), s.Radius(7), s.Background(mist))
		})
	})
}

func (v *lyricComparison) show(panel ui.Element, close func()) {
	panel.Style(s.Width(980), s.MaxWidth(s.Percent(94)), s.Height(650), s.MaxHeight(s.Percent(89)), s.Padding(22), s.Gap(12), s.Radius(10), enter)
	dialogTitle("file-text", v.name+"全文", close)
	ui.Row().Style(grow, s.Align(s.Stretch), s.Gap(14)).Children(func() {
		lyricReviewPane("文件中的值", v.old)
		lyricReviewPane("当前草稿", v.next)
	})
	ui.Row().Style(s.Justify(s.End), s.NoShrink(true)).Children(func() {
		action("", "返回更改列表", button, close)
	})
}
