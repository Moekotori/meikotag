package uiapp

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	practiceFill = iota
	practiceCheck
	practiceDone
)

func (a *App) practiceDialog(panel ui.Element) {
	close := func() { a.practice.Set(false) }
	panel.Style(s.Width(574), s.MaxWidth(s.Percent(94)), s.Padding(23, 26), s.Gap(16), s.Radius(14), enter)
	dialogTitle("mouse-pointer-click", "新手练习", close)
	practiceSong(a.backup.Peek(), a.counts.Peek().All > 0, close, func() {
		close()
		a.pick(false)
	})
}

// All song data belongs to the dialog. Even Ctrl+S only advances the
// exercise. There is no editor, library, draft history or real file here.
func practiceSong(backup, hasLibrary bool, close, choose func()) {
	const filename = "10 - 夏野 - 归途.wav"
	step := ui.NewSignal(practiceFill)
	suggestion := suggestFilename(filename)
	parsed := ui.NewSignal(suggestion)
	song, artist := ui.NewSignal(""), ui.NewSignal("")
	empty := func() bool { return strings.TrimSpace(song.Get()) == "" && strings.TrimSpace(artist.Get()) == "" }
	save := func() {
		if step.Peek() == practiceCheck && !ui.Untrack(empty) {
			step.Set(practiceDone)
		}
	}
	ui.Shortcut(ui.Cmd, ui.KeyS, save)
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		for i, name := range []string{"从文件名填入", "核对内容", "完成"} {
			if i > 0 {
				ui.Box().Style(rule, grow, s.When(func() bool { return step.Get() >= i }, s.Background(blue)))
			}
			reached := func() bool { return step.Get() >= i }
			ui.Row().Style(s.Gap(7)).Children(func() {
				ui.Box().Style(s.Width(23), s.Height(23), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
					s.Background(mist), s.TextColor(muted), s.When(reached, s.Background(cobalt), s.TextColor(onAccent))).Children(func() {
					ui.Show(func() bool { return step.Get() > i || step.Get() == practiceDone }, func() {
						icon("check-check", 14)
					}, func() {
						ui.Text(strconv.Itoa(i+1)).Style(figures, s.FontSize(12), s.FontWeight(s.Semibold))
					})
				})
				ui.Text(name).Style(caption, s.FontSize(13), s.When(reached, s.TextColor(blue), s.FontWeight(s.Medium)))
			})
		}
	})
	ui.Column().Style(s.Height(237), s.Gap(12), s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(14), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(52), s.Height(52), s.NoShrink(true)).Draw(drawRecord)
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Show(func() bool { return step.Get() == practiceDone }, func() {
					ui.Text(first(song.Peek(), "未填写曲名")).Style(title).Tooltip(song.Peek())
					ui.Text(first(artist.Peek(), "未填写艺术家")).Style(label).Tooltip(artist.Peek())
				}, func() {
					ui.Text(filename).Style(subhead, s.FontSize(17))
					ui.Text("示例歌曲，练习不会改动你的文件。").Style(caption)
				})
			})
		})
		ui.DynamicOn(step.Get, func(current int) {
			switch current {
			case practiceFill:
				ui.Text(func() string {
					if parsed.Get() != suggestion {
						return "现在歌名和歌手反了。再点一次「互换」就能换回来。"
					}
					return "这首歌叫「归途」，歌手是夏野。核对下方两项，点「一键填入」。"
				}).Style(label)
				filenameCard(parsed, parsed.Get, func() bool { return false }, func(h filenameHint) {
					song.Set(h.title)
					artist.Set(h.artist)
					step.Set(practiceCheck)
				})
			case practiceCheck:
				ui.Text(func() string {
					if strings.TrimSpace(song.Get()) == suggestion.artist && strings.TrimSpace(artist.Get()) == suggestion.title {
						return "歌名和歌手反了。可以直接修改，或点「上一步」互换。"
					}
					return "填入后还是草稿。试着修改歌名，或直接点「模拟保存」。"
				}).Style(label)
				field := func(name string, value *ui.Signal[string]) {
					ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
						ui.Text(name).Style(caption, s.Width(59))
						ui.TextInput(value).Label("练习"+name).Style(fieldStyle, grow)
					})
				}
				field("曲名", song)
				field("艺术家", artist)
			case practiceDone:
				ui.Box().Style(rule)
				ui.Text("练习完成").Style(title, s.FontSize(19), s.TextColor(green))
				ui.Text(keyText("编辑自己的歌时，按 Ctrl+D 查看更改，Ctrl+S 保存当前歌曲。")).Style(label)
				if backup {
					ui.Text("已开启备份，可以从「文件」页恢复上一次保存前的版本。").Style(caption)
				} else {
					ui.Text("当前已关闭备份。保存前请仔细核对，可在偏好设置中开启备份。").Style(caption, s.TextColor(amber))
				}
			}
		})
	})
	ui.Row().Style(before, s.Padding(14, 0, 0, 0), s.NoShrink(true), s.Gap(9)).Children(func() {
		ui.DynamicOn(step.Get, func(current int) {
			switch current {
			case practiceFill:
				ui.Text("只填空白，已有的内容会保留。").Style(caption, grow)
				action("", "退出练习", ghost, close)
			case practiceCheck:
				action("arrow-left", "上一步", ghost, func() { step.Set(practiceFill) })
				ui.Text(func() string {
					if empty() {
						return "至少填写一项才能继续。"
					}
					return "改曲名不会改变文件名。"
				}).Style(caption, grow)
				action("save", "模拟保存", primary, save).Disabled(empty).Tooltip(keyText("仅用于练习  ·  Ctrl+S"))
			case practiceDone:
				action("rotate-ccw", "再练一次", ghost, func() {
					parsed.Set(suggestion)
					step.Set(practiceFill)
				})
				ui.Spacer()
				if hasLibrary {
					action("arrow-right", "返回曲库", primary, close)
				} else {
					action("", "回到首页", button, close)
					action("file-plus-2", "选择自己的歌曲", primary, choose)
				}
			}
		})
	})
}
