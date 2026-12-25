package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"slices"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

const releaseArtMode = "比对封面与附件"

type releaseArtClient interface {
	ReleaseArt(context.Context, match.Album) ([]match.ArtChoice, error)
}
type artPicker struct {
	album    match.Album
	token    string
	choices  []match.ArtChoice
	selected map[int]media.Picture
}
type artPreview struct {
	image *ui.Bitmap
	sig   artwork.Signature
	data  []byte
	desc  string
}

func artThumbnail(ctx context.Context, data []byte) (*image.RGBA, error) {
	typ, cfg, err := media.CoverInfo(data)
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > 4000000 {
		select {
		case largeArtwork <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		defer func() { <-largeArtwork }()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var thumb *image.RGBA
	if typ == "image/jpeg" {
		thumb = artwork.JPEG(data, cfg.Width, cfg.Height, 480)
	}
	if thumb == nil {
		thumb = artwork.Thumbnail(data, 480)
	}
	if thumb == nil {
		return nil, errors.New("图片解码失败")
	}
	return thumb, nil
}
func compareArt(ctx context.Context, data []byte) (artPreview, error) {
	thumb, err := artThumbnail(ctx, data)
	if err != nil {
		return artPreview{}, err
	}
	return artPreview{image: ui.NewBitmap(thumb), sig: artwork.SignatureOf(thumb), data: data, desc: coverDescription(data, true)}, nil
}

func (a *App) coverSample(ctx context.Context, id int64, pending draft) (artPreview, error) {
	ts, err := a.db.Page(ctx, []int64{id})
	if err != nil {
		return artPreview{}, err
	}
	t, ok := ts[id]
	if !ok {
		return artPreview{}, media.ErrChanged
	}
	row := planFile{}
	o := planOptions{pending: changeset{id: pending}}
	if err := row.loadDraft(ctx, a.db, o, id); err != nil {
		return artPreview{}, err
	}
	r, err := row.readOriginal(ctx, a.db, o, t)
	if err != nil {
		return artPreview{}, err
	}
	if row.before.patch.ChangeCover {
		r.Cover = row.before.patch.Cover
	}
	if len(r.Cover) == 0 {
		return artPreview{desc: "尚无封面"}, nil
	}
	return compareArt(ctx, r.Cover)
}

func (p *artPicker) selectedPics() media.PictureList {
	var out media.PictureList
	for i := range p.choices {
		if v, ok := p.selected[i]; ok {
			out = append(out, v)
		}
	}
	return out
}

func (p *artPicker) toggle(idx int, v media.Picture) error {
	if _, ok := p.selected[idx]; ok {
		delete(p.selected, idx)
		return nil
	}
	if p.selected == nil {
		p.selected = make(map[int]media.Picture)
	}
	size := len(v.Data)
	for _, x := range p.selected {
		if v.Kind == 3 && x.Kind == 3 {
			return errors.New("一次只选一张主封面")
		}
		if bytes.Equal(v.Data, x.Data) {
			return errors.New("这张图片已选")
		}
		size += len(x.Data)
	}
	if len(p.selected) >= media.MaxPictures || size > media.MaxPictureBytes {
		return errors.New("每首最多 32 张图片，共 32 MiB")
	}
	p.selected[idx] = v
	return nil
}

// Build additions against the original gallery and the current draft. Do not
// replace a booklet merely because it happens to be the first picture.
func (b *localPlan) proposeGallery(ctx context.Context, row *planFile, r, local media.Record) error {
	o := b.opt
	if why := match.EditionOf(local.Tags).Conflict(o.edition, false); why != "" {
		return errors.New(why)
	}
	if !row.before.patch.ChangeCover {
		local.Cover = r.Cover
	}
	if !r.CanManagePictures() {
		if len(o.gallery) != 1 || o.gallery[0].Kind != 3 {
			return errors.New("当前格式仅支持主封面，未导入附件")
		}
		data := o.gallery[0].Data
		if !local.SameCover(data) && (!o.empty || !local.HasCover) {
			row.proposal = media.Patch{ChangeCover: true, Cover: data}
			if local.CoverDowngrade(data) {
				row.caution = "新封面分辨率较低，请核对"
			}
		} else {
			row.note = "主封面无变化"
		}
		return nil
	}
	base := row.before.patch.PictureBase
	ps := row.before.patch.Pictures
	if ps == nil {
		var err error
		ps, err = media.ReadPictures(ctx, r)
		if err != nil {
			return err
		}
		base = ps.Origin()
		if row.before.patch.ChangeCover {
			ps = ps.ReplaceMain(row.before.patch.Cover)
		}
	} else {
		ps = slices.Clone(ps)
	}
	changes := 0
	for _, v := range o.gallery {
		if slices.ContainsFunc(ps, func(p media.Picture) bool { return bytes.Equal(p.Data, v.Data) }) {
			continue
		}
		if v.Kind == 3 {
			if i := slices.IndexFunc(ps, func(p media.Picture) bool { return p.Kind == 3 }); i >= 0 {
				if o.empty {
					continue
				}
				if local.CoverDowngrade(v.Data) {
					row.caution = "新封面分辨率较低，请核对"
				}
				ps[i] = v
				changes++
				continue
			}
		}
		ps = append(ps, v)
		changes++
	}
	if changes == 0 {
		row.note = "已有相同图片或已保留原封面"
		return nil
	}
	if err := ps.Validate(); err != nil {
		return err
	}
	// Charge newly retained original image buffers only. The candidate images
	// and preexisting draft are immutable and shared across the whole plan.
	if row.before.patch.Pictures == nil {
		for _, pic := range ps {
			if !slices.ContainsFunc(o.gallery, func(v media.Picture) bool { return len(v.Data) > 0 && len(pic.Data) > 0 && &pic.Data[0] == &v.Data[0] }) {
				b.budget -= len(pic.Data)
			}
		}
	}
	row.proposal = ps.Patch()
	row.proposal.PictureBase = base
	row.note = fmt.Sprintf("新增或替换 %d 张，保留其余图片", changes)
	if slices.IndexFunc(ps, func(p media.Picture) bool { return p.Kind == 3 }) < 0 {
		row.caution = "没有正面封面，部分播放器会显示首张附件"
	}
	return nil
}
