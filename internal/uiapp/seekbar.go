package uiapp

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

// The overview represents actual line starts. Keep only their times, never
// a second copy of the lyric text. The detailed ruler owns word boundaries.
const maxCueTicks = 512
const seekInset float32 = 10

func overviewTimes(marks []int64) []int64 {
	if len(marks) <= maxCueTicks {
		if cap(marks) > maxCueTicks {
			return slices.Clone(marks)
		}
		return marks
	}
	out := make([]int64, maxCueTicks)
	for i := range out {
		out[i] = marks[i*(len(marks)-1)/(len(out)-1)]
	}
	return out
}

func (p *playback) seekbar(e *editor) {
	duration := func() int64 {
		if p.length > 0 {
			return p.length
		}
		return e.record.Millis
	}
	// Retain MyGo's capture, keyboard navigation and accessible slider value.
	slider := ui.Slider(p.fraction, 0, 1).OnChange(func() {
		ms := int64(math.Round(p.fraction.Peek() * float64(duration())))
		if p.dragMS.Peek() >= 0 {
			// The lyric list follows committed positions only.
			p.dragMS.Set(ms)
		} else {
			p.seek(ms)
		}
	}).Style(grow, s.MinWidth(66), s.Height(30), s.Cursor(s.CursorPointer)).Label("试听进度")
	// Switching between the library and timing desk can replace a captured
	// slider before the old control's cleanup runs.
	if p.dragMS.Peek() >= 0 {
		p.dragMS.Set(-1)
		if p.playing.Peek() {
			p.tick()
		} else {
			p.display(p.ms.Peek())
		}
	}
	p.slider = slider
	// The native slider keeps pointer capture. Preview the thumb and time
	// locally and seek once on release, even for a high-rate mouse.
	finish := func(commit bool) {
		ms := p.dragMS.Peek()
		if ms < 0 || p.slider != slider {
			return
		}
		p.dragMS.Set(-1)
		if commit {
			p.seek(ms)
		} else if p.playing.Peek() {
			p.tick()
		} else {
			p.display(p.ms.Peek())
		}
	}
	slider.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				p.dragMS.Set(p.ms.Peek())
				if p.length == 0 {
					p.length = e.record.Millis
				}
				if p.playing.Peek() {
					p.stopClock()
				}
			}
		case ui.PointerRelease:
			finish(true)
		case ui.PointerCancel:
			finish(false)
		}
	})
	ui.OnCleanup(func() {
		finish(false)
		if p.slider == slider {
			p.slider = ui.Element{}
		}
	})
	over := ui.NewSignal(false)
	probe := ui.NewSignal[int64](-1)
	desk := p.a.studio.Peek()
	slider.OnHover(func(in bool) {
		over.Set(in)
		if !in {
			probe.Set(-1)
		}
	}).OnPointerMove(func(x, y float32) {
		if length := duration(); length > 0 {
			fraction := max(0, min(1, (x-seekInset)/max(1, slider.Bounds().W-2*seekInset)))
			probe.Set(int64(math.Round(float64(length) * float64(fraction))))
		}
	}).Tooltip(func() string {
		ms := probe.Get()
		if ms < 0 {
			return "用方向键调整试听位置"
		}
		label := lyrics.Time(ms)
		if desk != nil {
			desk.tick.Get()
			if i := desk.at(ms); i >= 0 && ms < desk.book.EndAt(i) {
				line := strings.TrimSpace(desk.cue(i).Text)
				if line != "" {
					return label + "   " + previewLine(line)
				}
			}
		}
		return label
	}).TooltipFollowsPointer(s.Horizontal)
	hovering := ui.AnimateTo(func() float32 {
		if over.Get() {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 125 * time.Millisecond})
	ui.Watch(hovering.Get, func(_, _ float32) { slider.Repaint() })
	ui.Watch(probe.Get, func(_, _ int64) { slider.Repaint() })
	var marks []int64
	if desk != nil {
		ui.Watch(desk.tick.Get, func(_, _ int) {
			marks = marks[:0]
			n := len(desk.order)
			for i := range min(n, maxCueTicks) {
				idx := i
				if n > maxCueTicks {
					idx = i * (n - 1) / (maxCueTicks - 1)
				}
				marks = append(marks, desk.order[idx].ms)
			}
			slider.Repaint()
		})
	} else {
		ui.Watch(func() string {
			e.fields.Get()
			key := e.lyricKey.Get()
			return firstValue(e.values(key))
		}, func(raw, _ string) {
			marks = nil
			slider.Repaint()
			// Rapid selection changes must not create a parse backlog. Large
			// documents get their marks from the sheet when the desk opens.
			if raw == "" || len(raw) > 256<<10 {
				return
			}
			ctx, cancel := context.WithCancel(p.a.ctx)
			stop := p.a.c.After(110*time.Millisecond, func() {
				go func() {
					if ctx.Err() != nil {
						return
					}
					times := overviewTimes(lyrics.LineStarts(raw))
					if ctx.Err() != nil {
						return
					}
					p.a.c.Post(func() {
						if ctx.Err() == nil && slider.Valid() {
							marks = times
							slider.Repaint()
						}
					})
				}()
			})
			ui.OnCleanup(func() { stop(); cancel() })
		})
	}

	slider.Draw(func(paint *ui.Painter, b ui.Rect) {
		// MyGo maps its native slider's pointer range ten DIPs inside each end.
		x, y, w := b.X+seekInset, b.Y+b.H/2, b.W-2*seekInset
		if w <= 0 {
			return
		}
		hot := hovering.Peek()
		if paint.Pressed() {
			hot = 1
		}
		h := 3 + 2*hot
		at := w * float32(p.fraction.Peek())
		paint.Fill(ui.Rect{X: x, Y: y - h/2, W: w, H: h}, edge, 2)
		if at > 0 {
			paint.Fill(ui.Rect{X: x, Y: y - h/2, W: at, H: h}, blue, 2)
		}
		if length := duration(); length > 0 {
			if ms := probe.Peek(); ms >= 0 && hot > 0 && !paint.Pressed() {
				dx := min(w, w*float32(ms)/float32(length))
				paint.Fill(ui.Rect{X: x + min(dx, at), Y: y - h/2, W: max(dx, at) - min(dx, at), H: h}, blue.Alpha(.24*hot), 2)
				paint.Fill(ui.Rect{X: x + dx - 1, Y: y - 8, W: 2, H: 16}, blue.Alpha(.86*hot), 1)
			}
			last := float32(-5)
			for _, ms := range marks {
				dx := w * float32(ms) / float32(length)
				if dx < 0 || dx > w || dx-last < 3 {
					continue
				}
				last = dx
				c := muted.Alpha(.48)
				if dx <= at {
					c = blue
				}
				paint.Fill(ui.Rect{X: x + dx - .8, Y: y - 5 - hot, W: 1.6, H: 10 + 2*hot}, c, .8)
			}
		}
		r := 4 + 2*hot
		paint.Fill(ui.Rect{X: x + at - r - 1, Y: y - r - 1, W: 2*r + 2, H: 2*r + 2}, paper, r+1)
		paint.Fill(ui.Rect{X: x + at - r, Y: y - r, W: 2 * r, H: 2 * r}, blue, r)
	})
}

func previewLine(text string) string {
	count := 0
	for i, r := range text {
		if r == '\n' || r == '\r' || count >= 32 {
			return text[:i] + "…"
		}
		count++
	}
	return text
}
