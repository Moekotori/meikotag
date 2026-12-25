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
	stopAt        int64 // optional end of a CUE audition, in milliseconds
	comparison    *editor
	a             *App
	player        *audio.Player
	busy, playing *ui.Signal[bool]
	fraction      *ui.Signal[float64]
	ms            *ui.Signal[int64]
	length        int64
	auditionID    int64
	stop          func()
	offEnd        func()
	cancelOpen    context.CancelFunc
	openSlot      chan struct{}
	view          playbackView
	slider        ui.Element
	preview       *lyricPreview
	dragMS        *ui.Signal[int64]
	ended         bool
}

func newPlayback(a *App) *playback {
	p := &playback{a: a, busy: ui.NewSignal(false), playing: ui.NewSignal(false),
		fraction: ui.NewSignal(0.0), ms: ui.NewSignal(int64(0)), dragMS: ui.NewSignal[int64](-1), openSlot: make(chan struct{}, 1)}
	p.watchView()
	return p
}

func (p *playback) close() {
	p.stopClock()
	if p.cancelOpen != nil {
		p.cancelOpen()
		p.cancelOpen = nil
	}
	// The stream cleanup owns its voice. Detach its callback before closing
	// or the voice can retain the player and its entire read-ahead buffer.
	if p.offEnd != nil {
		p.offEnd()
		p.offEnd = nil
	}
	if p.player != nil {
		p.player.Close()
		p.player = nil
	}
}

func (p *playback) reset() {
	p.close()
	p.stopAt = 0
	p.auditionID = 0
	p.length = 0
	p.ended = false
	p.dragMS.Set(-1)
	p.busy.Set(false)
	p.playing.Set(false)
	p.ms.Set(0)
	p.fraction.Set(0)
}

func (p *playback) target() *editor {
	if p.comparison != nil {
		return p.comparison
	}
	if d := p.a.studio.Peek(); d != nil && d.file != nil {
		return d.file.reference.Peek()
	}
	return p.a.current.Peek()
}

func (p *playback) skip(delta int64) {
	if p.a.writing.Peek() || p.busy.Peek() || p.dragMS.Peek() >= 0 || p.target() == nil || p.a.c.FocusTakesText() {
		return
	}
	p.seek(p.position() + delta)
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
	p.ended = false
	p.display(ms)
	if p.player != nil {
		p.player.Seek(time.Duration(p.ms.Peek()) * time.Millisecond)
		if p.playing.Peek() {
			if !p.player.Playing() && (p.length <= 0 || p.ms.Peek() < p.length) {
				p.player.Play()
			}
			p.tick()
		}
	}
}

func (p *playback) toggle() {
	e := p.target()
	if e == nil || p.a.writing.Peek() {
		return
	}
	if p.busy.Peek() {
		p.close()
		p.busy.Set(false)
		return
	}
	if p.player != nil {
		p.stopClock()
		if p.player.Playing() {
			p.player.Pause()
			p.playing.Set(false)
			p.display(p.player.Position().Milliseconds())
			// Keep a short pause instant, then free the file and decoder.
			p.stop = p.a.c.After(5*time.Second, p.close)
		} else {
			if p.length > 0 && p.ms.Peek() >= p.length-25 {
				p.seek(0)
			}
			p.start()
		}
		return
	}
	p.busy.Set(true)
	ctx, cancel := context.WithCancel(p.a.ctx)
	p.cancelOpen = cancel
	record := e.record
	if record.Format == media.RawDSD || record.Format == media.RawPCM {
		record.Tags = e.allTags()
	}
	go func() {
		// A quick succession of skips must not start several read-ahead
		// buffers. A superseded request waiting for the slot costs no I/O.
		select {
		case <-ctx.Done():
			return
		case p.openSlot <- struct{}{}:
		}
		defer func() { <-p.openSlot }()
		if ctx.Err() != nil {
			return
		}
		play, err := audition.OpenRecord(ctx, record)
		if ctx.Err() != nil {
			if play != nil {
				play.Close()
			}
			return
		}
		discard := context.AfterFunc(ctx, func() {
			if play != nil {
				play.Close()
			}
		})
		p.a.c.Post(func() {
			if !discard() {
				return
			}
			if ctx.Err() != nil {
				if play != nil {
					play.Close()
				}
				return
			}
			// DSD and FFmpeg read from the context for the whole playback.
			p.busy.Set(false)
			if err != nil {
				cancel()
				p.cancelOpen = nil
				p.a.notice(fmt.Errorf("无法试听，仍可编辑标签 · %w", err))
				return
			}
			p.player = play
			p.length = play.Duration().Milliseconds()
			if p.length <= 0 {
				p.length = e.record.Millis
			}
			p.offEnd = play.OnEnd(func() {
				p.a.c.Post(func() {
					if p.player == play && p.playing.Peek() && !play.Playing() {
						p.tick()
					}
				})
			})
			if p.ended || p.length > 0 && p.ms.Peek() >= p.length {
				p.display(0)
			}
			if ms := p.ms.Peek(); ms > 0 {
				play.Seek(time.Duration(ms) * time.Millisecond)
			}
			p.start()
		})
	}()
}

func (p *playback) start() {
	p.ended = false
	p.player.Play()
	p.playing.Set(true)
	p.tick()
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
				Tooltip(name + keyText("  ·  Alt+") + key).
				Disabled(func() bool {
					ids := p.a.ids.Get()
					i := ids.Index(e.record.ID)
					return i < 0 || i+delta < 0 || i+delta >= ids.Len() || p.a.querying.Get() || p.a.writing.Get()
				})
		}
		if !precise {
			step("skip-back", "上一首", "↑", -1)
		}
		ui.Button("").Label("播放或暂停").Tooltip(func() string {
			if p.busy.Get() {
				return "取消打开音频  ·  空格"
			}
			return "试听或暂停  ·  空格"
		}).OnClick(p.toggle).
			Style(primary, s.Width(35), s.Height(35), s.Radius(18), s.Pressed(s.Scale(.96)), s.Padding(0)).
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
	clock := ui.NewMemo(func() int64 {
		ms := p.dragMS.Get()
		if ms < 0 {
			ms = p.ms.Get()
		}
		if !precise {
			return ms / 1000 * 1000
		}
		return ms
	})
	ui.Text(func() string { return format(clock.Get()) }).Style(caption, figures, s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.TextColor(body))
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
			ui.Button("").Label("定位当前曲目").Tooltip("在列表中定位这首歌  ·  F6").OnClick(func() {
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
			previous := "lyrics"
			// The editor and the player can both open the preview.
			ui.Watch(a.tab.Get, func(tab, from string) {
				if tab == "preview" && from != "" {
					previous = from
				}
			})
			previewing := func() bool { return a.tab.Get() == "preview" }
			name := func() string {
				if previewing() {
					return "收起预览"
				}
				return "预览歌词"
			}
			ui.Button("").Label(name).Tooltip(func() string {
				if previewing() {
					return "返回上次查看的标签页"
				}
				return "随试听进度滚动歌词"
			}).OnClick(func() {
				if a.tab.Peek() == "preview" {
					if previous == "extra" && a.mode.Peek() == simpleMode {
						previous = "tags"
					}
					a.tab.Set(previous)
				} else {
					a.tab.Set("preview")
				}
			}).Style(ghost, smallStyle, s.Height(34), s.FontSize(13), s.When(a.tightList, s.Padding(0, 4)),
				s.When(previewing, s.TextColor(blue), s.Background(tint))).Children(func() {
				icon("captions", 16)
				ui.Text(name).Style(s.NoWrap(true))
			})
			tool("file-pen-line", "详细编辑歌词", func() { a.openDesk(e) }).Tooltip(keyText("展开逐行与逐字编辑  ·  Ctrl+L"))
		})
	})
}
