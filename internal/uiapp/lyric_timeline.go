package uiapp

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

// The ruler is one native surface. The pointer owns a transient preview
// until release, so a drag is one undo step and cancellation edits nothing.
type ruler struct {
	d     *lyricDesk
	area  ui.Element
	hover *ui.Signal[bool]
	grab  *edgeDrag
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
		r := &ruler{d: d, hover: ui.NewSignal(false)}
		short := func() bool { return d.a.c.Size().Get().Height < 710 }
		ui.Column().Style(before, s.NoShrink(true), s.Gap(5), s.Padding(9, 0, 12, 0), s.When(short, s.Padding(6, 0, 7, 0))).Children(func() {
			ui.Show(func() bool { return !short() }, func() {
				ui.Row().Style(s.Gap(8), s.Height(21)).Children(func() {
					ui.Text("当前行").Style(caption, s.TextColor(body), s.FontWeight(s.Medium))
					ui.Text(func() string {
						d.tick.Get()
						i := d.current.Get()
						return lyrics.Time(d.cue(i).Start) + "   –   " + lyrics.Time(d.book.EndAt(i))
					}).Style(caption)
					ui.Spacer()
					ui.Text("点击定位，拖动分界线调整时间").Style(caption, s.FontSize(12))
				})
			})
			r.area = ui.Box().Label("逐字时间轴").Style(s.Width(s.Fill), s.Height(67), s.Overflow(s.Clip), s.Cursor(s.CursorPointer), s.When(r.hover, s.Cursor(s.CursorResizeEW)), s.When(short, s.Height(53)))
			r.area.Draw(r.draw).OnPointer(r.pointer).OnHover(func(in bool) {
				if !in && r.grab == nil {
					r.hover.Set(false)
				}
			})
			ui.Watch(func() [4]int64 {
				return [4]int64{int64(d.current.Get()), int64(d.tick.Get()), int64(d.word.Get()), d.a.player.ms.Get()}
			}, func(_, _ [4]int64) { r.area.Repaint() })
			ui.Watch(d.mode.Get, func(_, _ string) { r.area.Repaint() })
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
	h, hit := closestEdge(c, end, axis, ev.X)
	hit = hit && ev.Y >= 21
	switch ev.Kind {
	case ui.PointerPress:
		if hit {
			d.follow.Set(false)
			r.grab = &edgeDrag{row: row, revision: d.revision, cue: c, end: end, axis: axis, handle: h, startX: ev.X, at: h.at}
			r.hover.Set(true)
		} else {
			pos := axis.position(ev.X)
			if ev.Y >= 21 {
				for j, w := range c.Words {
					if pos >= w.Start && pos <= c.WordEnd(j, end) {
						d.mode.Set("word")
						d.selectWord(j, false)
						pos = w.Start
						break
					}
				}
			}
			d.a.player.seek(pos)
		}
	case ui.PointerMove:
		if g := r.grab; g != nil {
			if g.row != row || g.revision != d.revision || g.handle.index >= len(c.Words) {
				r.grab = nil
				r.hover.Set(false)
				r.area.Repaint()
				return
			}
			if math.Abs(float64(ev.X-g.startX)) > 1 || g.moved {
				g.moved = true
				g.cue, g.at = moveBoundary(c, g.end, g.handle, g.axis.position(ev.X))
			}
		} else {
			r.hover.Set(hit)
		}
	case ui.PointerCancel:
		r.grab = nil
		r.hover.Set(false)
	case ui.PointerRelease:
		g := r.grab
		r.grab = nil
		r.hover.Set(hit)
		if g == nil || g.row != row || g.revision != d.revision {
			return
		}
		if g.moved && g.at != g.handle.at {
			d.remember(row, "")
			d.book.Cues[row] = g.cue
			d.mark(true, true)
		}
		if g.handle.index >= 0 {
			d.selectWord(g.handle.index, false)
		}
		if !d.a.player.playing.Peek() {
			d.a.player.seek(g.at)
		}
	}
	r.area.Repaint()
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
	for ms := (x.from + step - 1) / step * step; ms <= x.to; ms += step {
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
	playing := d.a.player.ms.Peek()
	rect := func(j int, text string, start, end int64) {
		left := max(float32(0), x.left(start))
		right := min(b.W, x.left(end))
		width := right - left
		if width < 1 {
			return
		}
		color, fg := tint, blue
		if j >= 0 && d.word.Peek() == j && d.mode.Peek() == "word" {
			color, fg = cobalt, white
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
}
