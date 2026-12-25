package uiapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type transferBatch struct {
	report  *collectionReport
	rows    []int
	reverse bool
	fields  organize.TransferOptions
	// Only used by the single preview builder, released when the page is closed.
	artwork map[[32]byte][]byte
}

func (b *transferBatch) retained(p *media.Patch) int {
	n := previewTagBytes(p.Tags)
	if len(p.Cover) == 0 {
		return n
	}
	if b.artwork == nil {
		b.artwork = map[[32]byte][]byte{}
	}
	key := sha256.Sum256(p.Cover)
	if prior := b.artwork[key]; bytes.Equal(prior, p.Cover) {
		p.Cover = prior
		return n
	}
	b.artwork[key] = p.Cover
	return n + len(p.Cover)
}

func (b *transferBatch) pair(i int) (organize.Song, organize.Song, organize.Finding) {
	f := b.report.findings[b.rows[i]]
	dst, src := f.Members[0], f.Members[1]
	if b.reverse {
		dst, src = src, dst
	}
	return b.report.songs[dst], b.report.songs[src], f
}

func (a *App) previewTransfers(v *collectionView, rows []int, reverse bool) {
	if len(rows) == 0 || !a.canWrite() {
		return
	}
	o := v.fields
	if !o.Text && !o.Personal && !o.Lyrics && !o.Sidecars && !o.Cover {
		a.c.Toast("请先选择要迁移的内容")
		return
	}
	b := &transferBatch{report: v.report, rows: rows, reverse: reverse, fields: o}
	ids := make([]int64, min(256, len(rows)))
	for i := range ids {
		dst, _, _ := b.pair(i)
		ids[i] = dst.ID
	}
	a.organizer.Set(nil)
	a.preparePlan(planOptions{mode: transferMode, transfer: b, collection: v, ids: ids})
}
func (p *reviewPlan) more() int {
	if b := p.opt.transfer; b != nil {
		return len(b.rows) - len(p.rows)
	}
	return len(p.remaining)
}

func (b *transferBatch) propose(ctx context.Context, i int, row *planFile, folders *media.RhythmFolders) error {
	dst, src, item := b.pair(i)
	r := row.original
	if item.Kind == organize.Editions {
		return errors.New("版本或标识冲突，已跳过")
	}
	if dst.ID != r.ID || !dst.Matches(r) {
		return media.ErrChanged
	}
	if err := folders.Check(ctx, filepath.Dir(src.Path)); err != nil {
		return err
	}
	st, err := os.Stat(src.Path)
	if err != nil {
		return err
	}
	to, err := os.Stat(r.Path)
	if err != nil {
		return err
	}
	if os.SameFile(st, to) {
		return errors.New("来源与目标指向同一个文件")
	}
	donor, err := media.Read(src.Path)
	if err != nil {
		return err
	}
	if !src.Matches(donor) {
		return media.ErrChanged
	}
	o := b.fields
	if o.Sidecars {
		paths := lyrics.FindSidecars(ctx, src.Path)
		if len(paths) > 0 {
			side, err := companionTracks(ctx, paths)
			if err != nil {
				return err
			}
			if !o.Lyrics {
				for k := range donor.Tags {
					if media.IsLyrics(k) {
						delete(donor.Tags, k)
					}
				}
			}
			for k, vs := range side {
				if x := donor.Tags.First(k); x != "" {
					if !lyrics.SameTrack(k, x, vs[0]) {
						return errors.New("同名歌词与标签中的歌词冲突，请只选一种来源")
					}
					continue
				}
				donor.Tags[k] = vs
			}
			o.Lyrics = true
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	row.proposal, err = o.Propose(donor, row.local(), row.before.patch)
	if err != nil {
		return err
	}
	row.note = "来源  ·  " + src.Path
	if row.proposal.Empty() {
		row.note = "没有可迁移的差异，已保留现有字段和草稿"
		return nil
	}
	var warnings []string
	if row.proposal.ChangeCover && row.local().CoverDowngrade(row.proposal.Cover) {
		warnings = append(warnings, "来源封面分辨率较低，请核对")
	}
	if item.Kind != organize.Reliable {
		warnings = append(warnings, item.Note)
	}
	if len(row.proposal.Tags.LyricsKeys()) > 0 && src.Millis != dst.Millis {
		d := src.Millis - dst.Millis
		if d > 100 || d < -100 {
			warnings = append(warnings, fmt.Sprintf("时长相差 %d 毫秒，请试听核对歌词", max(d, -d)))
		}
	}
	row.caution = strings.Join(warnings, " · ")
	return nil
}
