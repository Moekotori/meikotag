package uiapp

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var vinylSheen = ui.ConicGradient{Stops: []ui.GradientStop{
	{At: 0, Color: rgb(0x222947)}, {At: .08, Color: rgb(0x353e65)},
	{At: .15, Color: rgb(0x65719c)}, {At: .2, Color: rgb(0x404973)},
	{At: .29, Color: rgb(0x242a49)}, {At: .39, Color: rgb(0x31395b)},
	{At: .44, Color: rgb(0x525d85)}, {At: .5, Color: rgb(0x222947)},
	{At: 1, Color: rgb(0x222947)},
}}

type recordBounds ui.Rect

func (b recordBounds) circle(f float32) ui.Rect {
	w := min(b.W, b.H) * f
	return ui.Rect{X: b.X + (b.W-w)/2, Y: b.Y + (b.H-w)/2, W: w, H: w}
}

func drawWelcomeVinyl(p *ui.Painter, b ui.Rect) {
	d := min(b.W, b.H)
	circle := recordBounds(b).circle
	p.Shadow(circle(1), d/2, 0, 8, 19, -3, s.Hex("#29335c38"))
	p.FillConicGradient(circle(1), vinylSheen, d/2)
	for _, f := range []float32{.97, .92, .9, .86, .81, .79, .74, .69, .67, .61, .59, .54, .52} {
		p.Border(circle(f), s.Hex("#dae1ff38"), .8, d/2)
	}
	p.Fill(circle(.46), s.Hex("#ffa5c1"), d/2)
	p.Border(circle(.407), s.Hex("#fff3ee"), 1.4, d/2)
	p.Fill(circle(.13), s.Hex("#ff799e"), d/2)
	p.Fill(circle(.05), s.Hex("#323961"), d/2)
}

func drawRecord(p *ui.Painter, b ui.Rect) {
	d := min(b.W, b.H)
	circle := recordBounds(b).circle
	p.Fill(circle(1), s.Hex("#191c26"), d/2)
	p.Border(circle(.989), s.Hex("#383d4d"), 1, d/2)
	for _, f := range []float32{.93, .913, .895, .818, .799, .745, .72, .695, .63, .614, .54, .52, .50, .48} {
		p.Border(circle(f), s.Hex("#303544"), .85, d/2)
	}
	p.Fill(circle(.39), cobalt, d/2)
	p.Border(circle(.33), onAccent.Alpha(.65), 1, d/2)
	p.Fill(circle(.04), paper, d/2)
}

// Use the vector logo so the jacket stays sharp at high display scales.
func (a *App) welcomeRecord(size float32) {
	over := ui.NewSignal(false)
	sleeve := ui.Box().Style(s.Width(size*1.55), s.Height(size*1.16), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Radius(24)).
		Label("打开音乐文件").Role(ui.RoleButton).Focusable().OnHover(over.Set).OnClick(func() { a.pick(false) })
	hot := func() bool { return over.Get() || sleeve.Focused() }
	sleeve.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(size*.15), s.Left(size*.56), s.Width(size*.94), s.Height(size*.94),
			s.Enter(s.X(-size*.44)), s.When(hot, s.X(size*.08)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 350 * time.Millisecond, Ease: ui.EaseOut}, Pose: true})).
			Draw(drawWelcomeVinyl)

		ui.Box().Style(s.Position(s.Absolute), s.Top(size*.08), s.Left(size*.055), s.Width(size), s.Height(size),
			s.Padding(size*.026), s.Background(rgb(0xffffff)), s.Radius(size*.08), s.Rotate(-7),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 24, Color: s.Hex("#34367133")}),
			s.When(hot, s.Rotate(-10), s.Y(-4)), glide).Children(func() {
			ui.Box().Style(grow, s.Overflow(s.Clip), s.Radius(size*.059),
				ui.GradientFill(ui.LinearGradient{From: rgb(0x9adfff), To: rgb(0xebe8ff), Angle: 145})).Children(func() {
				raw, _ := assets.ReadFile("assets/logo.svg")
				mascot := ui.MustParseSVG(raw)
				ui.Image(mascot).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})

		// The little stars echo the hairpin on the sleeve.
		charm := func(name string, x, y, side, tilt float32, color s.Color) {
			icon(name, size*side).IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(size*x), s.Top(size*y),
				s.TextColor(color), s.Rotate(tilt), s.When(hot, s.Y(-5), s.Rotate(tilt+9)), glide)
		}
		charm("twinkle", -.065, .005, .145, -12, rgb(0xffc854))
		charm("twinkle", .065, -.038, .067, 9, rgb(0xff99ba))
		charm("music-notes", 1.21, -.015, .156, 12, rgb(0x7396f8))
		charm("twinkle", 1.46, .15, .088, 8, rgb(0xff9bb9))
		charm("twinkle", 1.38, .95, .115, 10, rgb(0xffc854))
	})
}
