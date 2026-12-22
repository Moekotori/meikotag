package uiapp

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// All motion is driven by MyGo's frame clock. Nothing schedules a tick when
// the UI is at rest. Pose transitions respect Windows' reduced-motion setting.
func transition(ms int, pose, colors bool) s.Attr {
	return ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: time.Duration(ms) * time.Millisecond, Ease: ui.EaseOut},
		Colors:    colors, Pose: pose, Opacity: true,
	})
}

var (
	followMotion = ui.Animation{Duration: 175 * time.Millisecond, Ease: ui.EaseOut}
	move         = transition(105, true, true)
	wash         = transition(95, false, true)
	glide        = transition(165, true, false)
	panelIn      = s.Of(s.Enter(s.Y(3), s.Opacity(.85)), transition(125, true, false))
	appear       = s.Of(s.Enter(s.Opacity(0)), transition(125, false, false))
	feedback     = s.Of(s.Enter(s.Opacity(0), s.Y(2)), s.Exit(s.Opacity(0)), transition(105, true, false))
	enter        = s.Of(s.Enter(s.Y(8), s.Opacity(0)), s.Exit(s.Y(4), s.Opacity(0)), ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: 165 * time.Millisecond, Ease: ui.EaseOut},
		Pose:      true, Opacity: true, ExitDuration: 100 * time.Millisecond,
	}))
)

// Keep selection independent from the hover wash. The mark grows in
// place, so even a fast series of selections never changes row geometry.
func selectionMark(on func() bool, inset float32) {
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(inset), s.Bottom(inset),
		s.Width(3), s.Radius(1.5), s.Background(blue),
		s.Opacity(0), s.ScaleY(.2), s.When(on, s.Opacity(1), s.ScaleY(1)), glide)
}

// A tab change has a direction. Rebuilding a draft or opening another
// track in the same tab should never move the inputs under the pointer.
func pageMotion(from, to int) s.Attr {
	if from == to {
		return s.Of()
	}
	offset := float32(9)
	if to < from {
		offset = -offset
	}
	return s.Of(s.Enter(s.X(offset), s.Opacity(.72)), transition(145, true, false))
}

// A short glide gives adjacent cues continuity, but a distant search hit
// should not mount intermediate virtual rows or flash through their text.
func revealCue[T any](list *ui.ListElement[T, int], index int) {
	first, last := list.Visible()
	if last > first && index >= first-3 && index <= last+3 {
		list.ScrollTo(index, s.Center, followMotion)
	} else {
		list.ScrollTo(index, s.Center)
	}
}

func (a *App) syncMotion() {
	mode := ui.MotionSystem
	if a.reduceMotion.Peek() {
		mode = ui.MotionReduced
	}
	a.c.SetMotion(mode)
}

// Keep a single indicator alive when the panel changes. The underline can
// reverse mid-flight without disturbing input focus in the new page.
func tabStrip(items []scopeChoice, active func() string, set func(string), width float32) {
	ui.Row().Style(s.Height(40), s.NoShrink(true)).Children(func() {
		for _, item := range items {
			on := func() bool { return active() == item.id }
			ui.Button("").Label(item.name).OnClick(func() { set(item.id) }).
				Style(ghost, s.Width(width), s.Height(36), s.Padding(0), s.Radius(6), s.FontSize(14), s.TextColor(muted),
					s.When(on, s.TextColor(blue), s.FontWeight(s.Semibold)), s.Hover(s.Background(hover))).
				Children(func() { ui.Text(item.name).Style(s.NoWrap(true)) })
		}
		const mark = 30
		ui.Box().Style(s.Position(s.Absolute), s.Height(2.5), s.Width(mark), s.Radius(1.25), s.Bottom(0),
			s.Left((width-mark)/2), s.Background(blue),
			s.X(func() float32 {
				id := active()
				for i, item := range items {
					if item.id == id {
						return width * float32(i)
					}
				}
				return 0
			}), glide)
	})
}
