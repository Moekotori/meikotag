package uiapp

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

// The ruler is one native surface. The pointer owns a transient preview
// until release, so a drag is one undo step and cancellation edits nothing.
type ruler struct {
	d            *lyricDesk
	area, cursor ui.Element
	hover        *ui.Signal[bool]
	strength     *ui.Animated
	near         int64
	probe        int64
	grab         *edgeDrag
}
type edgeDrag struct {
	row      int
	revision uint64
	cue      lyrics.Cue
	end      int64
	axis     timeAxis
	handle   boundary
	startX   float32
	moved    bool
	at       int64
}
type boundary struct {
	index int
	end   bool
	at    int64
}
type timeAxis struct {
	from, to int64
	width    float32
}

func (x timeAxis) left(ms int64) float32 {
	return float32(ms-x.from) / float32(max(1, x.to-x.from)) * x.width
}
func (x timeAxis) position(px float32) int64 {
	return x.from + int64(math.Round(float64(max(0, min(px, x.width))/max(1, x.width))*float64(x.to-x.from)))
}
func (d *lyricDesk) axis(w float32) timeAxis {
	start, end := d.bounds()
	pad := max(100, (end-start)/14)
	return timeAxis{max(0, start-pad), end + pad, w}
}

// The ruler ticks are continuous. The word lane snaps both the preview
// and the click to the same word onset.
func (x timeAxis) target(c lyrics.Cue, end int64, px, py float32) (int64, int) {
	ms := x.position(px)
	if py >= 21 {
		for j, w := range c.Words {
			if ms >= w.Start && ms <= c.WordEnd(j, end) {
				return w.Start, j
			}
		}
	}
	return ms, -1
}
func closestEdge(c lyrics.Cue, end int64, x timeAxis, px float32) (boundary, bool) {
	dist := float32(6.5)
	var best boundary
	hit := false
	try := func(i int, finish bool, ms int64) {
		delta := float32(math.Abs(float64(x.left(ms) - px)))
		if delta <= dist {
			dist = delta
			hit = true
			best = boundary{i, finish, ms}
		}
	}
	if len(c.Words) == 0 {
		try(-1, false, c.Start)
		try(-1, true, end)
	}
	for j, w := range c.Words {
		try(j, false, w.Start)
		try(j, true, c.WordEnd(j, end))
	}
	return best, hit
}
func moveBoundary(c lyrics.Cue, finish int64, h boundary, ms int64) (lyrics.Cue, int64) {
	clamp := func(v, lo, hi int64) int64 {
		if hi < lo {
			return h.at
		}
		return min(hi, max(lo, v))
	}
	if h.index < 0 {
		if h.end {
			c.End = max(c.Start+1, ms)
			return c, c.End
		}
		c.Start = clamp(ms, 0, finish-1)
		if c.End == 0 {
			c.End = finish
		}
		return c, c.Start
	}
	c.Words = slices.Clone(c.Words)
	j := h.index
	w := &c.Words[j]
	if h.end {
		upper := int64(5_999_999_999)
		if j+1 < len(c.Words) {
			upper = c.Words[j+1].Start
		}
		ms = clamp(ms, w.Start+1, upper)
		if j == len(c.Words)-1 && (h.at == finish || ms > finish) {
			c.End = ms
		}
		w.End = ms
	} else {
		lower := int64(0)
		if j > 0 {
			lower = c.Words[j-1].Start + 1
		}
		ms = clamp(ms, lower, c.WordEnd(j, finish)-1)
		if j > 0 {
			prev := &c.Words[j-1]
			if prev.End == w.Start || prev.End > ms {
				prev.End = ms
			}
		} else if c.Start == w.Start || ms < c.Start {
			c.Start = ms
		}
		w.Start = ms
	}
	return c, ms
}

func (d *lyricDesk) timeline() {
	ui.Show(func() bool {
		d.tick.Get()
		i := d.current.Get()
		return d.cue(i).Start >= 0 && d.book.EndAt(i) > d.cue(i).Start
	}, func() {
		r := &ruler{d: d, hover: ui.NewSignal(false), near: -1, probe: -1}
		r.strength = ui.AnimateTo(func() float32 {
			if r.hover.Get() {
				return 1
			}
			return 0
		}, ui.Animation{Duration: 105 * time.Millisecond, Ease: ui.EaseOut})
		short := func() bool { return d.a.c.Size().Get().Height < 710 }
		ui.Column().Style(before, s.NoShrink(true), s.Gap(5), s.Padding(9, 0, 12, 0), s.When(short, s.Padding(6, 0, 7, 0)), s.Enter(s.Y(5)), glide).Children(func() {
			ui.Show(func() bool { return !short() }, func() {
				ui.Row().Style(s.Gap(8), s.Height(28)).Children(func() {
					ui.Text(func() string { return fmt.Sprintf("第 %d 行", d.current.Get()+1) }).Style(caption, s.TextColor(body), s.FontWeight(s.Medium))
					ui.Text(func() string {
						d.tick.Get()
						i := d.current.Get()
						return lyrics.Time(d.cue(i).Start) + "   –   " + lyrics.Time(d.book.EndAt(i))
					}).Style(caption, figures)
					ui.Spacer()
					ui.Show(func() bool { return d.a.c.Size().Get().Width >= 1250 }, func() {
						ui.Text("拖动分界线调整时间").Style(caption, s.FontSize(12))
						vline(14)
					})
					ui.Text(func() string {
						d.tick.Get()
						if d.mode.Get() == "word" && len(d.cue(d.current.Get()).Words) > 0 {
							return fmt.Sprintf("第 %d 字", d.word.Get()+1)
						}
						return "整行"
					}).Style(caption)
					action("", "−10 ms", ghost, func() { d.nudge(-10, true) }).Style(smallStyle, s.Padding(0, 6), s.Height(26)).Tooltip("提前 10 毫秒  ·  Alt+←")
					action("", "+10 ms", ghost, func() { d.nudge(10, true) }).Style(smallStyle, s.Padding(0, 6), s.Height(26)).Tooltip("推迟 10 毫秒  ·  Alt+→")
				})
			})
			r.area = ui.Box().Label("逐字时间轴").Focusable().Style(s.Width(s.Fill), s.Height(74), s.Overflow(s.Clip), s.Cursor(s.CursorPointer), s.When(r.hover, s.Cursor(s.CursorResizeEW)), s.When(short, s.Height(53)))
			r.area.OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 && r.grab != nil {
					r.grab = nil
					r.hover.Set(false)
					r.near, r.probe = -1, -1
					r.area.Repaint()
					r.cursor.Repaint()
					return true
				}
				if (k.Key == ui.KeyLeft || k.Key == ui.KeyRight) && (k.Mods == 0 || k.Mods == ui.Shift) && r.grab == nil {
					delta := int64(10)
					if k.Mods == ui.Shift {
						delta = 100
					}
					if k.Key == ui.KeyLeft {
						delta = -delta
					}
					d.nudge(delta, true)
					return true
				}
				return false
			})
			r.area.Draw(r.draw).OnPointer(r.pointer).OnHover(func(in bool) {
				if !in && r.grab == nil {
					r.hover.Set(false)
					r.probe = -1
					r.cursor.Repaint()
				}
			})
			// Keep text shaping and the time grid out of playback frames.
			r.area.Children(func() {
				r.cursor = ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0)).IgnoreInput(true).Draw(r.drawCursor)
			})
			ui.Watch(func() [3]int {
				return [3]int{d.current.Get(), d.tick.Get(), d.word.Get()}
			}, func(_, _ [3]int) { r.area.Repaint(); r.cursor.Repaint() })
			ui.Watch(d.mode.Get, func(_, _ string) { r.area.Repaint() })
			ui.Watch(d.a.player.ms.Get, func(_, _ int64) { r.cursor.Repaint() })
			ui.Watch(d.a.player.playing.Get, func(_, _ bool) { r.cursor.Repaint() })
			ui.Watch(r.strength.Get, func(_, _ float32) { r.cursor.Repaint() })
			ui.Watch(d.current.Get, func(_, _ int) {
				r.hover.Set(false)
				r.grab = nil
				r.near = -1
				r.probe = -1
			})
		})
	})
}
func (r *ruler) pointer(ev ui.PointerEvent) {
	if ev.Button != 0 {
		return
	}
	d := r.d
	size := r.area.Bounds()
	axis := d.axis(size.W)
	row := d.current.Peek()
	c := d.cue(row)
	end := d.book.EndAt(row)
	wasDragging := r.grab != nil
	h, hit := closestEdge(c, end, axis, ev.X)
	hit = hit && ev.Y >= 21
	if hit && r.grab == nil {
		r.near = h.at
	}
	switch ev.Kind {
	case ui.PointerPress:
		r.probe = -1
		d.follow.Set(false)
		if hit {
			r.grab = &edgeDrag{row: row, revision: d.revision, cue: c, end: end, axis: axis, handle: h, startX: ev.X, at: h.at}
			r.hover.Set(true)
		} else {
			pos, j := axis.target(c, end, ev.X, ev.Y)
			if j >= 0 {
				d.mode.Set("word")
				d.selectWord(j, false)
			}
			d.a.player.seek(pos)
		}
	case ui.PointerMove:
		if g := r.grab; g != nil {
			if g.row != row || g.revision != d.revision || g.handle.index >= len(c.Words) {
				r.grab = nil
				r.hover.Set(false)
				r.area.Repaint()
				r.cursor.Repaint()
				return
			}
			if math.Abs(float64(ev.X-g.startX)) > 1 || g.moved {
				g.moved = true
				g.cue, g.at = moveBoundary(c, g.end, g.handle, g.axis.position(ev.X))
			}
		} else {
			r.hover.Set(hit)
			r.probe = -1
			if !hit {
				r.probe, _ = axis.target(c, end, ev.X, ev.Y)
			}
		}
	case ui.PointerCancel:
		r.grab = nil
		r.probe = -1
		r.hover.Set(false)
	case ui.PointerRelease:
		g := r.grab
		r.grab = nil
		r.hover.Set(hit)
		if g == nil || g.row != row || g.revision != d.revision {
			return
		}
		if g.moved && g.at != g.handle.at {
			r.near = g.at
			r.hover.Set(ev.Y >= 21 && math.Abs(float64(g.axis.left(g.at)-ev.X)) <= 6.5)
			d.remember(row, "")
			d.book.Cues[row] = g.cue
			d.mark(true, false)
		}
		if g.handle.index >= 0 {
			d.selectWord(g.handle.index, false)
		}
		if !d.a.player.playing.Peek() {
			d.a.player.seek(g.at)
		}
	}
	if wasDragging || r.grab != nil {
		r.area.Repaint()
	}
	r.cursor.Repaint()
}

var axisLabel = s.Of(s.FontSize(11), s.NoWrap(true), s.SingleLine(true))
var beatLabel = s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.NoWrap(true), s.SingleLine(true))

func (r *ruler) draw(p *ui.Painter, b ui.Rect) {
	d := r.d
	c := d.selected()
	finish := d.book.EndAt(d.current.Peek())
	x := d.axis(b.W)
	if g := r.grab; g != nil && g.row == d.current.Peek() && g.revision == d.revision {
		c = g.cue
		x = g.axis
		if c.End > 0 {
			finish = c.End
		}
	}
	if x.to <= x.from || b.W <= 0 || c.Start < 0 {
		return
	}
	step := int64(50)
	for x.left(x.from+step) < 76 && step < 10_000_000_000 {
		if step == 50 {
			step = 100
		} else if step == 200 {
			step = 500
		} else {
			step *= 2
		}
	}
	top := b.Y + 23
	h := b.H - 26
	if h < 4 {
		return
	}
	for ms := x.from / step * step; ms <= x.to; ms += step {
		for j := int64(1); j < 5; j++ {
			at := ms + step*j/5
			if at >= x.from && at <= x.to {
				px := b.X + x.left(at)
				p.Line(px, top-3, px, top, 1, edge)
			}
		}
		if ms < x.from {
			continue
		}
		px := b.X + x.left(ms)
		label := lyrics.Time(ms)
		if step >= 1000 && ms%1000 == 0 {
			label = timeCode(ms)
		}
		shape := p.ShapeText(label, axisLabel, 0)
		if px-shape.Width/2 >= b.X && px+shape.Width/2 <= b.X+b.W {
			p.Text(shape, px-shape.Width/2, b.Y+1, muted)
		}
		p.Line(px, b.Y+16, px, top, 1, edge)
	}
	p.Fill(ui.Rect{X: b.X, Y: top, W: b.W, H: h}, soft, 4)
	rect := func(j int, text string, start, end int64) {
		left := max(float32(0), x.left(start))
		right := min(b.W, x.left(end))
		width := right - left
		if width < 1 {
			return
		}
		color, fg := tint, blue
		if j >= 0 && d.word.Peek() == j && d.mode.Peek() == "word" {
			color, fg = cobalt, onAccent
		}
		box := ui.Rect{X: b.X + left + 1, Y: top, W: max(1, width-2), H: h}
		p.Fill(box, color, 4)
		p.Fill(ui.Rect{X: b.X + left, Y: top + 3, W: 1.5, H: h - 6}, blue.Alpha(.65), .7)
		if j == len(c.Words)-1 || j >= 0 && j+1 < len(c.Words) && end != c.Words[j+1].Start {
			p.Fill(ui.Rect{X: b.X + right - 1, Y: top + 3, W: 1.5, H: h - 6}, blue.Alpha(.65), .7)
		}
		if width >= 18 {
			label := p.ShapeText(strings.TrimSpace(text), beatLabel, max(8, width-8))
			p.Text(label, box.X+(box.W-label.Width)*.5, top+(h-label.Height)*.5, fg)
		}
	}
	if len(c.Words) == 0 {
		rect(-1, c.Text, c.Start, finish)
	} else {
		for i, w := range c.Words {
			rect(i, w.Text, w.Start, c.WordEnd(i, finish))
		}
	}
}

func (r *ruler) drawCursor(p *ui.Painter, b ui.Rect) {
	top, h := b.Y+23, b.H-26
	if b.W <= 0 || h < 4 {
		return
	}
	x := r.d.axis(b.W)
	player := r.d.a.player
	playing := player.ms.Peek()
	if g := r.grab; g != nil {
		x = g.axis
	} else if player.playing.Peek() && player.player != nil && !p.ReduceMotion() && playing >= x.from && playing <= x.to {
		// Use the audio clock, so a seek, pause or loop cannot leave a
		// tween playing ahead. Off-screen and paused cursors request nothing.
		playing = player.player.Position().Milliseconds()
		if playing >= x.from && playing <= x.to {
			p.RepaintNext()
		}
	}
	if g := r.grab; g != nil && g.moved {
		playing = g.at
		label := p.ShapeText(fmt.Sprintf("%s  %+d ms", lyrics.Time(playing), playing-g.handle.at), axisLabel, 0)
		left := b.X + max(0, min(x.left(playing)-label.Width/2, b.W-label.Width-10))
		p.Fill(ui.Rect{X: left, Y: b.Y, W: label.Width + 10, H: 18}, ink, 4)
		p.Text(label, left+5, b.Y+1, paper)
	}
	if playing >= x.from && playing <= x.to {
		pos := b.X + x.left(playing)
		p.Line(pos, top-3, pos, b.Y+b.H, 1.5, danger)
		p.Fill(ui.Rect{X: pos - 3, Y: top - 5, W: 6, H: 6}, danger, 3)
	}
	if r.grab == nil && r.probe >= x.from && r.probe <= x.to {
		pos := b.X + x.left(r.probe)
		label := p.ShapeText(lyrics.Time(r.probe), axisLabel, 0)
		left := max(b.X, min(pos-label.Width/2-5, b.X+b.W-label.Width-10))
		p.Fill(ui.Rect{X: left, Y: b.Y, W: label.Width + 10, H: 18}, ink, 4)
		p.Text(label, left+5, b.Y+1, paper)
		p.Line(pos, top-4, pos, b.Y+b.H, 1.5, blue.Alpha(.75))
		return
	}
	// Keep the exact grab point visible even at a shared word boundary.
	near, hot := r.near, r.strength.Peek()
	if r.grab != nil {
		near, hot = r.grab.at, 1
	}
	if hot <= 0 || near < x.from || near > x.to {
		return
	}
	pos := b.X + x.left(near)
	hw := 1 + 3*hot
	p.Fill(ui.Rect{X: pos - hw, Y: top - 1, W: 2 * hw, H: h + 2}, cobalt.Alpha(hot), hw)
	p.Fill(ui.Rect{X: pos - .75, Y: top + h*.31, W: 1.5, H: h * .38}, onAccent.Alpha(hot), .75)
	if r.grab == nil || !r.grab.moved {
		label := p.ShapeText(lyrics.Time(near), axisLabel, 0)
		left := max(b.X, min(pos-label.Width/2-5, b.X+b.W-label.Width-10))
		p.Fill(ui.Rect{X: left, Y: b.Y, W: label.Width + 10, H: 18}, cobalt.Alpha(hot), 4)
		p.Text(label, left+5, b.Y+1, onAccent.Alpha(hot))
	}
}
