package uiapp

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The record only moves when the empty library opens or the user hovers.
// It shares the existing jacket artwork and never needs a second bitmap.
func drawRecord(p *ui.Painter, b ui.Rect) {
	d := min(b.W, b.H)
	circle := func(f float32) ui.Rect {
		w := d * f
		return ui.Rect{X: b.X + (b.W-w)/2, Y: b.Y + (b.H-w)/2, W: w, H: w}
	}
	p.Fill(circle(1), s.Hex("#191c26"), d/2)
	p.Border(circle(.989), s.Hex("#383d4d"), 1, d/2)
	for _, f := range []float32{.93, .913, .895, .818, .799, .745, .72, .695, .63, .614, .54, .52, .50, .48} {
		p.Border(circle(f), s.Hex("#303544"), .85, d/2)
	}
	p.Fill(circle(.39), cobalt, d/2)
	p.Border(circle(.33), onAccent.Alpha(.65), 1, d/2)
	p.Fill(circle(.04), paper, d/2)
}

func (a *App) startPanel() {
	small := func() bool { return a.c.Size().Get().Height < 715 }
	ui.Row().Style(s.Gap(47), s.When(small, s.Gap(38))).Children(func() {
		ui.DynamicOn(small, func(short bool) {
			size := float32(250)
			if short {
				size = 201
			}
			over := ui.NewSignal(false)
			sleeve := ui.Box().Style(s.Width(size*1.39), s.Height(size), s.NoShrink(true), s.Cursor(s.CursorPointer)).
				Label("打开音乐文件").Role(ui.RoleButton).Focusable().OnHover(over.Set).OnClick(func() { a.pick(false) })
			hot := func() bool { return over.Get() || sleeve.Focused() }
			sleeve.Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Top(size*.028), s.Left(size*.43), s.Width(size*.944), s.Height(size*.944),
					s.Enter(s.X(-size*.38)), s.When(hot, s.X(19)),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 350 * time.Millisecond, Ease: ui.EaseOut}, Pose: true})).
					Draw(drawRecord)
				// The jacket only belongs to the empty view. Size it for the
				// current display and release it when the library takes over.
				ui.DynamicOn(a.c.Scale().Get, func(scale float32) {
					data, _ := assets.ReadFile("assets/sleeve.webp")
					bitmap := decode(data, min(640, max(1, int(size*scale+.5))))
					albumImage(bitmap, size, 3).Style(s.Shadow(s.BoxShadow{Y: 7, Blur: 20, Color: s.Hex("#161c3826")}),
						s.When(hot, s.X(-3)), glide)
				})
			})
		})
		ui.Column().Style(grow, s.Gap(6)).Children(func() {
			ui.Text("打开音乐").Style(title, s.FontSize(32), s.LetterSpacing(-.7), s.When(small, s.FontSize(27)))
			ui.Text(func() string {
				if a.advanced() {
					return "拖入音乐、文件夹或歌词文件"
				}
				return "拖入歌曲，改好信息后点「保存标签」。"
			}).Style(caption, s.FontSize(14), s.Margin(0, 0, 12, 0), s.When(small, s.Margin(0, 0, 4, 0)))
			for i, item := range []struct {
				icon, title, hint, key string
				run                    func()
			}{
				{"file-plus-2", "选择音乐文件", "可选一首或多首", "Ctrl + O", func() { a.pick(false) }},
				{"folder-plus", "添加文件夹", "包括子文件夹", "Ctrl + Shift + O", func() { a.pick(true) }},
				{"captions", "打开歌词", "单独编辑歌词文件", "Ctrl + Shift + L", a.pickLyrics},
			} {
				look := ghost
				keyColor := muted
				if i == 0 {
					look = primary
					keyColor = onAccent
				}
				ui.Button("").Label(item.title).Tooltip(item.key).OnClick(item.run).Style(look, s.Height(42), s.Padding(0, 13), s.Gap(12), s.Justify(s.Start), s.When(small, s.Height(36))).Children(func() {
					icon(item.icon, 18)
					ui.Text(item.title).Style(s.FontSize(15), s.FontWeight(s.Medium))
					ui.Spacer()
					ui.Text(func() string {
						if a.advanced() {
							return item.key
						}
						return item.hint
					}).Style(caption, figures, s.FontSize(12), s.TextColor(keyColor))
				})
			}
			ui.Show(a.showTips, a.practiceInvite)
		})
	})
}
