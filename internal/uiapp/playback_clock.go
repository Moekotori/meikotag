package uiapp

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Only the transport schedules visual playback updates. Capture and pause
// sample the player directly, regardless of the display cadence.
type playbackView struct {
	hidden, precise bool
	scale           float32
	from, to        int64
}

func (p *playback) watchView() {
	c := p.a.c
	hidden, scale := c.WindowHidden(), c.Scale()
	ui.Watch(func() playbackView {
		v := playbackView{hidden: hidden.Get(), scale: scale.Get() * c.Zoom()}
		if d := p.a.studio.Get(); d != nil {
			v.precise = true
			if d.loop.Get() {
				d.current.Get()
				d.tick.Get()
				from, to := d.bounds()
				if from >= 0 && to > from {
					v.from, v.to = from, to
				}
			}
		}
		return v
	}, func(v, _ playbackView) {
		p.view = v
		if p.playing.Peek() {
			p.tick()
		}
	})
}

func (p *playback) stopClock() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

func (p *playback) display(ms int64) {
	ms = max(0, ms)
	if p.length > 0 {
		ms = min(p.length, ms)
		p.fraction.Set(float64(ms) / float64(p.length))
	}
	p.ms.Set(ms)
}

// In the library wake about once per physical pixel, at a second boundary
// or at the next visible lyric change. The timing desk has its own 25 Hz
// budget, independent of the monitor refresh rate. Zero means no timer.
func (v playbackView) delay(ms, length int64, width float32, preview *lyricPreview) time.Duration {
	var wait int64
	switch {
	case v.hidden:
		if v.to == 0 {
			return 0
		}
		wait = v.to - ms
	case v.precise:
		wait = 40
	default:
		wait = 250
		if pixels := int64(width * v.scale); pixels > 0 && length > 0 {
			wait = min(wait, max(40, length/pixels))
		}
		wait = min(wait, 1000-ms%1000)
		if preview != nil {
			if i, _ := slices.BinarySearch(preview.edges, ms+1); i < len(preview.edges) {
				wait = min(wait, preview.edges[i]-ms)
			}
		}
	}
	if v.to > 0 {
		wait = min(wait, v.to-ms)
	}
	return time.Duration(max(16, wait)) * time.Millisecond
}

func (p *playback) tick() {
	p.stopClock()
	if p.player == nil || p.dragMS.Peek() >= 0 {
		return
	}
	v := p.view
	if p.length > 0 && v.to > p.length {
		v.to = p.length
		if v.from >= v.to {
			v.to = 0
		}
	}
	ms := p.player.Position().Milliseconds()
	on := p.player.Playing()
	if p.stopAt > 0 && ms >= p.stopAt {
		p.reset()
		return
	}
	if !on {
		if err := p.player.Err(); err != nil {
			p.close()
			p.playing.Set(false)
			p.a.notice(fmt.Errorf("试听中断 · %w", err))
			return
		}
	}
	if v.to > 0 && ms >= v.to {
		p.player.Seek(time.Duration(v.from) * time.Millisecond)
		if !on {
			p.player.Play()
			on = p.player.Playing()
		}
		ms = v.from
	}
	if !on {
		p.ended = true
		p.playing.Set(false)
		p.display(ms)
		p.close()
		return
	}
	var width float32
	if !v.hidden {
		p.display(ms)
		if !v.precise && p.slider.Valid() {
			width = p.slider.Bounds().W - 2*seekInset
		}
	}
	delay := v.delay(ms, p.length, width, p.preview)
	if p.stopAt > ms && (delay == 0 || delay.Milliseconds() > p.stopAt-ms) {
		delay = time.Duration(max(int64(1), p.stopAt-ms)) * time.Millisecond
	}
	if delay > 0 {
		p.stop = p.a.c.After(delay, p.tick)
	}
}
