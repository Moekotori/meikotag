package uiapp

import (
	"context"
	"fmt"
	"meikotag/internal/dsd"
	"meikotag/internal/media"
	"meikotag/internal/preview"
	"os"
	"strings"
	"time"

	"meikotag/internal/lyrics"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/aiff"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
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
		var err error
		var play *audio.Player
		switch record.Format {
		case media.SACD:
			err = fmt.Errorf("整碟镜像仅支持编辑标签，打轴可选择参考音频")
		case media.RawDSD, "DSF", "DFF":
			if record.Format == media.RawDSD {
				var layout string
				record.Stream.Rate, record.Stream.Channels, layout, err = media.RawSettings(record.Tags)
				record.Stream.Block, record.Stream.LSB, record.Stream.Size = 1, layout == "LSB", record.Size
			} else if record.Stream.Size == 0 {
				record, err = media.Read(record.Path)
			}
			if err == nil {
				var dec *dsd.Decoder
				dec, err = dsd.Open(ctx, record.Path, record.Stream)
				if err == nil {
					play = audio.NewPlayer(dec)
				}
			}
		default:
			var f *os.File
			f, err = os.Open(record.Path)
			if err == nil {
				play, err = audio.OpenStream(f)
				if err != nil {
					f.Close()
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			switch strings.ToUpper(e.record.Format) {
			case "DSF", "DFF", "DSDIFF", "DSD", "TAK", "APE", "WAV", "WAVE", "W64", "RIFX", "RF64", "BW64", "WV", "WMA", "ASF", "MP2", "MP3", "MPC", "TTA", "OGA", "OGG", "OPUS", "SPX", "M4A", "M4B", "MP4", "AAC", "ALAC", "FLAC", "AIF", "AIFF", "AIFC":
				var d *preview.Decoder
				d, err = preview.Open(ctx, e.record.Path, e.record.Millis)
				if err == nil {
					play = audio.NewPlayer(d)
				}
			}
		}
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
func (p *playback) transport(e *editor, precise bool) {
	ui.Button("").Label("播放或暂停").Tooltip("试听或暂停  ·  空格").OnClick(p.toggle).Style(ghost, s.Width(37), s.Height(37), s.Radius(18.5), s.Pressed(s.Scale(.93)), s.Padding(0), s.TextColor(ink)).Children(func() {
		ui.Show(p.busy, func() { ui.Spinner().Style(s.Width(17), s.Height(17)) }, func() {
			ui.DynamicOn(p.playing.Get, func(on bool) {
				if on {
					icon("pause-solid", 20).Style(appear)
				} else {
					icon("play-solid", 20).Style(appear)
				}
			})
		})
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
func (a *App) listenBar() {
	ui.Row().Style(before, s.Height(66), s.NoShrink(true), s.Background(mist), s.Padding(0, 17), s.Gap(9)).Children(func() {
		ui.DynamicOn(a.current.Get, func(e *editor) {
			if e == nil {
				ui.Text("选择曲目试听").Style(caption)
				return
			}
			ui.Row().Style(s.Width(s.Percent(26)), s.MaxWidth(310), s.Gap(11), s.MinWidth(140), s.NoShrink(true)).Children(func() {
				ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) { albumImage(b, 42, 4).Style(appear) })
				ui.Column().Style(grow, s.Gap(2)).Children(func() {
					ui.Text(func() string { e.fields.Get(); return first(firstValue(e.values("TITLE")), e.record.DisplayTitle()) }).Style(subhead, s.FontSize(14)).Tooltip(e.record.Path)
					ui.Text(func() string { e.fields.Get(); return first(firstValue(e.values("ARTIST")), "未知艺术家") }).Style(caption, s.FontSize(12))
				})
			})
			a.player.transport(e, false)
			vline(16)
			action("captions", "编辑歌词", ghost, func() { a.openDesk(e) }).Style(smallStyle, s.TextColor(blue)).Tooltip("展开逐行与逐字编辑   Ctrl+L")
		})
	})
}
