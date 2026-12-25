package uiapp

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func (o *planOptions) setCandidates(items []match.Candidate) {
	o.tracks = make([]organize.Track, len(items))
	o.works = nil
	o.workChoice = nil
	for i, v := range items {
		o.tracks[i] = organize.Track{Tags: v.Tags.Copy(), Millis: v.Millis}
		if len(v.Works) > 1 {
			if o.works == nil {
				o.works = make(map[int][]media.Tags)
			}
			o.works[i] = v.Works
		}
	}
}

// A selection owns both the thumbnail and the exact bytes used in the plan.
// While a selected release is loading, picture is nil. A completed request
// with no usable image publishes an empty picture.
type albumPicture struct {
	thumb *ui.Bitmap
	data  []byte
}

type albumPicker struct {
	a                    *App
	window               *organizer
	ctx                  context.Context
	cancelCover          context.CancelFunc
	records              *ui.Signal[[]match.Album]
	selected             *ui.Signal[int]
	picture              *ui.Signal[*albumPicture]
	busy, withArt, empty *ui.Signal[bool]
	token, info          *ui.Signal[string]
}

func (p *albumPicker) reset() {
	if p.cancelCover != nil {
		p.cancelCover()
		p.cancelCover = nil
	}
	p.selected.Set(-1)
	p.records.Set(nil)
	p.picture.Set(nil)
	p.info.Set("输入专辑名、发行编号或链接后搜索。")
}

func (p *albumPicker) lookup(source, term, region string) {
	p.reset()
	p.busy.Set(true)
	p.info.Set("正在查询专辑…")
	ctx := p.request(source)
	go func() {
		items, err := p.a.online.Albums(ctx, source, term, region)
		p.finish(err, func() {
			p.records.Set(items)
			if len(items) == 0 {
				p.info.Set("没找到专辑，请换个关键词或检查发行编号。")
			} else {
				p.info.Set(fmt.Sprintf("找到 %d 张专辑，选择发行版本可预览封面。", len(items)))
			}
		})
	}()
}

// Only the Discogs API needs the per-dialog token. Cover fetches use
// their own cancellable context without it.
func (p *albumPicker) request(source string) context.Context {
	if source == match.Discogs {
		return match.WithDiscogsToken(p.ctx, p.token.Peek())
	}
	return p.ctx
}

func (p *albumPicker) finish(err error, apply func()) {
	p.a.c.Post(func() {
		if p.ctx.Err() != nil || p.a.organizer.Peek() != p.window {
			return
		}
		p.busy.Set(false)
		if err != nil {
			p.info.Set(err.Error())
			return
		}
		apply()
	})
}

func (p *albumPicker) choose(i int) {
	list := p.records.Peek()
	if p.busy.Peek() || i < 0 || i >= len(list) {
		return
	}
	if p.cancelCover != nil {
		p.cancelCover()
	}
	ctx, stop := context.WithCancel(p.ctx)
	p.cancelCover = stop
	p.selected.Set(i)
	p.picture.Set(nil)
	p.info.Set("正在获取封面…")
	album := list[i]
	go func() {
		data, err := p.a.online.AlbumCover(ctx, album)
		var pic albumPicture
		if err == nil && ctx.Err() == nil {
			if thumb := decodeFor(ctx, data, 450); thumb != nil {
				pic = albumPicture{thumb: thumb, data: data}
			}
		}
		p.a.c.Post(func() {
			if ctx.Err() != nil || p.a.organizer.Peek() != p.window {
				return
			}
			p.picture.Set(&pic)
			if p.busy.Peek() {
				return
			}
			if pic.thumb == nil {
				p.info.Set("未取得可用封面。可重选此版本重试。")
				return
			}
			p.info.Set(coverDescription(pic.data, true))
		})
	}()
}

func (p *albumPicker) selection() *match.Album {
	list, i := p.records.Get(), p.selected.Get()
	if p.busy.Get() || i < 0 || i >= len(list) {
		return nil
	}
	return &list[i]
}

func (p *albumPicker) pairDisabled() bool {
	return p.selection() == nil || p.withArt.Get() && p.picture.Get() == nil
}

func (p *albumPicker) pair() {
	album := ui.Untrack(p.selection)
	if album == nil || p.withArt.Peek() && p.picture.Peek() == nil {
		return
	}
	p.busy.Set(true)
	p.info.Set("正在获取曲目表…")
	o := planOptions{mode: albumMode, ids: p.window.ids, empty: p.empty.Peek()}
	if p.withArt.Peek() {
		o.cover = p.picture.Peek().data
	}
	ctx := p.request(album.Source)
	go func() {
		items, err := p.a.online.AlbumTracks(ctx, *album)
		if err == nil {
			o.setCandidates(items)
		}
		p.finish(err, func() {
			p.a.organizer.Set(nil)
			p.a.preparePlan(o)
		})
	}()
}
