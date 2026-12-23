package uiapp

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

type artExample struct {
	before, after     *ui.Bitmap
	from, to, problem string
	delta             string
}

// Prefer the open editor. Otherwise sample at most six tracks without
// retaining the selection's full draft map in a background goroutine.
func (a *App) sampleCover(ctx context.Context, ids []int64, cur *editor) *ui.Signal[*artInput] {
	if cur != nil && len(cur.art()) > 0 && slices.Contains(ids, cur.record.ID) {
		return ui.NewSignal(&artInput{name: cur.record.DisplayTitle(), data: cur.art()})
	}
	type source struct {
		id              int64
		onDisk, changed bool
		cover           []byte
	}
	candidates := make([]source, min(len(ids), 6))
	for i := range candidates {
		d := a.drafts[ids[i]]
		candidates[i] = source{id: ids[i], onDisk: d.onDisk, changed: d.patch.ChangeCover, cover: d.patch.Cover}
	}
	own := ui.NewSignal[*artInput](nil)
	go func() {
		sample := &artInput{}
		for _, src := range candidates {
			if ctx.Err() != nil {
				return
			}
			t, err := a.db.Track(src.id)
			if err != nil {
				continue
			}
			if src.onDisk {
				d, err := readDraft(ctx, a.db, src.id)
				if err != nil {
					continue
				}
				src.cover, src.changed = d.patch.Cover, d.patch.ChangeCover
			}
			if !src.changed {
				src.cover, _ = media.ReadCover(t.Path)
			}
			if len(src.cover) > 0 {
				sample = &artInput{name: t.DisplayTitle(), data: src.cover}
				break
			}
		}
		a.c.Post(func() {
			if ctx.Err() == nil {
				own.Set(sample)
			}
		})
	}()
	return own
}

type artSample struct {
	artworkSettings
	image *artInput
}

func (a *App) watchArtwork(ctx context.Context, read func() artworkSettings, own *ui.Signal[*artInput]) *ui.Signal[*artExample] {
	example := ui.NewSignal(&artExample{problem: "正在准备示例…"})
	ui.Watch(func() artSample {
		settings := read()
		src := settings.input
		if src == nil {
			src = own.Get()
		}
		return artSample{settings, src}
	}, func(state, _ artSample) {
		o := state.adjust
		c := &a.choices
		if state.valid() && (o != c.Adjust || state.empty != c.MissingArt || state.smaller != c.Smaller) {
			c.Adjust, c.MissingArt, c.Smaller = o, state.empty, state.smaller
			a.savePrefsSoon()
		}
		sub, stop := context.WithCancel(ctx)
		ui.OnCleanup(stop)
		if state.image == nil {
			return
		}
		if len(state.image.data) == 0 {
			example.Set(&artExample{problem: "选区前几首没有可预览的封面，可选择本地图片。"})
			return
		}
		example.Set(&artExample{problem: "正在处理样图…"})
		go func() {
			select {
			case <-sub.Done():
				return
			case <-time.After(140 * time.Millisecond):
			}
			v := buildArtExample(sub, state)
			if sub.Err() == nil {
				a.c.Post(func() {
					if sub.Err() == nil {
						example.Set(v)
					}
				})
			}
		}()
	})
	return example
}

func buildArtExample(ctx context.Context, state artSample) *artExample {
	raw := state.image.data
	out, err := adjustArtwork(ctx, raw, state.adjust)
	if err != nil {
		return &artExample{problem: err.Error()}
	}
	v := &artExample{}
	v.before = decodeFor(ctx, raw, 300)
	v.from = coverDescription(raw, true)
	v.after, v.to = v.before, v.from
	if !bytes.Equal(out, raw) && ctx.Err() == nil {
		v.after = decodeFor(ctx, out, 300)
		v.to = coverDescription(out, true)
	}
	switch {
	case state.input == nil && state.smaller && len(out) >= len(raw):
		v.delta = "保留原图"
	case len(out) < len(raw):
		v.delta = fmt.Sprintf("减小 %.0f%%", 100*float64(len(raw)-len(out))/float64(len(raw)))
	case len(out) > len(raw):
		v.delta = fmt.Sprintf("增大 %.0f%%", 100*float64(len(out)-len(raw))/float64(len(raw)))
	default:
		v.delta = "体积不变"
	}
	return v
}
