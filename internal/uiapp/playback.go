package uiapp

import (
	"context"
	"fmt"
	"meikotag/internal/media"
	"time"

	"meikotag/internal/audition"
	"meikotag/internal/lyrics"

	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type playback struct {
	a             *App
	player        *audio.Player
	busy, playing *ui.Signal[bool]
	fraction      *ui.Signal[float64]
	ms            *ui.Signal[int64]
	length        int64
	auditionID    int64
	stop          func()
	seq           int
	cancel        context.CancelFunc
}

func newPlayback(a *App) *playback {
	return &playback{a: a, busy: ui.NewSignal(false), playing: ui.NewSignal(false), fraction: ui.NewSignal(0.0), ms: ui.NewSignal(int64(0))}
}
func (p *playback) close() {
	p.seq++
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	if p.player != nil {
		p.player.Close()
		p.player = nil
	}
}
func (p *playback) reset() {
	p.close()
	p.auditionID = 0
	p.length = 0
	p.busy.Set(false)
	p.playing.Set(false)
	p.ms.Set(0)
	p.fraction.Set(0)
}
func (p *playback) tick() {
	if p.player == nil {
		return
	}
	if err := p.player.Err(); err != nil {
		p.close()
		p.playing.Set(false)
		p.a.notice(fmt.Errorf("试听中断 · %w", err))
		return
	}
	ms := p.player.Position().Milliseconds()
	if d := p.a.studio.Peek(); d != nil && d.loop.Peek() && p.playing.Peek() {
		start, end := d.bounds()
		if start >= 0 && end > start && ms >= end {
			p.player.Seek(time.Duration(start) * time.Millisecond)
			if !p.player.Playing() {
				p.player.Play()
			}
			ms = start
		}
	}
	p.ms.Set(ms)
	p.playing.Set(p.player.Playing())
	if !p.playing.Peek() {
		if err := p.player.Err(); err != nil {
			p.a.notice(err)
			p.close()
			return
		}
	}
	if p.length > 0 {
		p.fraction.Set(min(1, float64(p.ms.Peek())/float64(p.length)))
	}
	if p.playing.Peek() {
		delay := 100 * time.Millisecond
		if p.a.studio.Peek() != nil {
			delay = 40 * time.Millisecond
		}
		p.stop = p.a.c.After(delay, p.tick)
	}
}
func (p *playback) target() *editor {
	if d := p.a.studio.Peek(); d != nil && d.file != nil {
		return d.file.reference.Peek()
	}
	return p.a.current.Peek()
}
func (p *playback) seek(ms int64) {
	e := p.target()
	if e == nil {
		if p.a.studio.Peek() != nil {
			p.ms.Set(max(0, ms))
		}
		return
	}
	if p.length == 0 {
		p.length = e.record.Millis
	}
	ms = max(0, ms)
	if p.length > 0 {
		ms = min(p.length, ms)
	}
	p.ms.Set(ms)
	if p.length > 0 {
		p.fraction.Set(float64(ms) / float64(p.length))
	}
	if p.player != nil {
		p.player.Seek(time.Duration(ms) * time.Millisecond)
	}
}
func (p *playback) toggle() {
	e := p.target()
	if e == nil || p.busy.Peek() || p.a.writing.Peek() {
		return
	}
	if p.player != nil {
		if p.stop != nil {
			p.stop()
		}
		if p.player.Playing() {
			p.player.Pause()
			p.playing.Set(false)
		} else {
			if p.length > 0 && p.ms.Peek() >= p.length-25 {
				p.seek(0)
			}
			p.player.Play()
			p.tick()
		}
		return
	}
	p.busy.Set(true)
	p.seq++
	seq := p.seq
	ctx, cancel := context.WithCancel(p.a.ctx)
	p.cancel = cancel
	record := e.record
	if record.Format == media.RawDSD {
		record.Tags = e.allTags()
	}
	go func() {
		play, err := audition.OpenRecord(ctx, record)
		if ctx.Err() != nil {
			if play != nil {
				play.Close()
			}
			return
		}
		p.a.c.Post(func() {
			if p.seq != seq {
				if play != nil {
					play.Close()
				}
				return
			}
			p.busy.Set(false)
			if err != nil {
				cancel()
				p.a.notice(fmt.Errorf("此格式暂时无法试听，仍可编辑标签 · %w", err))
				return
			}
			p.player = play
			p.length = play.Duration().Milliseconds()
			if p.length <= 0 {
				p.length = e.record.Millis
			}
			p.seek(p.ms.Peek())
			play.Play()
			p.tick()
		})
	}()
}

// Capture directly from the decoder, independent of the UI tick rate.
func (p *playback) position() int64 {
	if p.player != nil && p.player.Playing() {
		return p.player.Position().Milliseconds()
	}
	return p.ms.Peek()
}

// A transport step keeps playing only when the user was already listening.
// The active ID gates the deferred play, including rapid skips during I/O.
func (a *App) stepTrack(delta int) {
	if a.writing.Peek() || a.querying.Peek() || a.studio.Peek() != nil {
		return
	}
	ids := a.ids.Peek()
	i := ids.Index(a.active.Peek())
	next := i + delta
	if i < 0 || next < 0 || next >= ids.Len() {
		return
	}
	id := ids.At(next)
	if a.player.playing.Peek() || a.player.busy.Peek() || a.player.auditionID != 0 {
		a.player.auditionID = id
	}
	a.active.Set(id)
	a.showTrack(id, true)
}

func (a *App) showTrack(id int64, animate bool) {
	if a.list == nil || !a.list.Valid() || id == 0 {
		return
	}
	i := a.ids.Peek().Index(id)
	if i < 0 {
		return
	}
	first, last := a.list.Visible()
	if animate && last > first && i >= first-2 && i <= last+2 {
		a.list.ScrollTo(i, 0, followMotion)
	} else {
		a.list.ScrollTo(i, 0)
	}
}

func (a *App) audition(id int64) {
	if a.cell.Peek().id == id {
		return
	}
	if a.writing.Peek() || ui.Untrack(a.choosing) || id != a.active.Peek() {
		return
	}
	if e := a.current.Peek(); e != nil && e.record.ID == id {
		a.player.toggle()
	} else if a.failure.Peek() == "" {
		a.player.auditionID = id
	}
}

func (p *playback) transport(e *editor, precise bool) {
	ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
		step := func(icon, name, key string, delta int) {
			tool(icon, name, func() { p.a.stepTrack(delta) }).Style(s.Width(29), s.Height(34)).
				Tooltip(name + "  ·  Alt+" + key).
				Disabled(func() bool {
					ids := p.a.ids.Get()
					i := ids.Index(e.record.ID)
					return i < 0 || i+delta < 0 || i+delta >= ids.Len() || p.a.querying.Get() || p.a.writing.Get()
				})
		}
		if !precise {
			step("skip-back", "上一首", "↑", -1)
		}
		ui.Button("").Label("播放或暂停").Tooltip("试听或暂停  ·  空格").OnClick(p.toggle).
			Style(primary, s.Width(37), s.Height(37), s.Radius(19), s.Hover(s.Scale(1.045)), s.Pressed(s.Scale(.94)), s.Padding(0)).
			Disabled(p.a.writing).Children(func() {
			ui.Show(p.busy, func() { ui.Spinner().Style(s.Width(17), s.Height(17)) }, func() {
				ui.DynamicOn(p.playing.Get, func(on bool) {
					if on {
						icon("pause-solid", 18).Style(appear)
					} else {
						icon("play-solid", 18).Style(s.Margin(0, 0, 0, 2), appear)
					}
				})
			})
		})
		if !precise {
			step("skip-forward", "下一首", "↓", 1)
		}
	})
	format := timeCode
	width := float32(44)
	if precise {
		format = lyrics.Time
		width = 82
	}
	ui.Text(func() string { return format(p.ms.Get()) }).Style(caption, figures, s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.TextColor(body))
	p.seekbar(e)
	ui.Text(format(e.record.Millis)).Style(caption, figures, s.NoShrink(true))
}
func (a *App) listenBar(shown *ui.Signal[*editor]) {
	stale := func() bool { return shown.Get() != a.current.Get() }
	ui.Row().IgnoreInput(stale).AccessHidden(stale).Style(before, s.Height(69), s.NoShrink(true), a.wallFill(wallPlayer, soft), a.wallBorder(), s.Padding(0, 15), s.Gap(8), s.When(a.tightList, s.Padding(0, 9), s.Gap(4))).Children(func() {
		ui.DynamicOn(shown.Get, func(e *editor) {
			if e == nil {
				ui.Text(func() string {
					if a.active.Get() != 0 && a.failure.Get() == "" {
						return "正在读取歌曲…"
					}
					return "选择曲目试听"
				}).Style(caption)
				return
			}
			ui.Button("").Label("定位当前曲目").Tooltip("在列表中定位这首歌").OnClick(func() {
				a.showTrack(e.record.ID, true)
				if a.list != nil && a.list.Valid() {
					a.list.Focus()
				}
			}).
				Style(ghost, s.Height(54), s.Width(s.Percent(25)), s.MaxWidth(295), s.Gap(10), s.Padding(0, 4), s.MinWidth(124), s.NoShrink(true), s.Justify(s.Start)).Children(func() {
				ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) { albumImage(b, 43, 4).Style(appear) })
				ui.Column().Style(grow, s.Gap(2)).Children(func() {
					ui.Text(func() string { e.fields.Get(); return first(firstValue(e.values("TITLE")), e.record.DisplayTitle()) }).Style(subhead, s.FontSize(14))
					ui.Text(func() string { e.fields.Get(); return first(firstValue(e.values("ARTIST")), "未知艺术家") }).Style(caption, s.FontSize(12))
				})
			})
			a.player.transport(e, false)
			vline(16)
			action("captions", "预览歌词", ghost, func() { a.tab.Set("preview") }).
				Style(smallStyle, s.Height(34), s.FontSize(13), s.When(a.tightList, s.Padding(0, 4)), s.TextColor(blue),
					s.When(func() bool { return a.tab.Get() == "preview" }, s.Background(tint))).Tooltip("随试听进度滚动歌词")
			tool("file-pen-line", "详细编辑歌词", func() { a.openDesk(e) }).Tooltip("展开逐行与逐字编辑  ·  Ctrl+L")
		})
	})
}
