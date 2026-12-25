package uiapp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/analysis"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const gainMode = "测量单曲与整专响度"

type gainRequest struct {
	track, album, migrate bool
	measure               func(context.Context, string) (*analysis.Loudness, error)
}

func (a *App) gainDialog(w *organizer) {
	track, album := ui.NewSignal(w.gain == nil || w.gain.track), ui.NewSignal(w.gain != nil && w.gain.album)
	ui.Text("本地测量，只更新响度标签。ReplayGain 目标为 −18 LUFS，Opus 为 −23 LUFS。").Style(caption, s.SingleLine(false), s.LineHeight(1.5), s.NoShrink(true)).
		Tooltip("使用 FFmpeg 完整分析音频，计算增益和线性真峰值")
	migrate := ui.NewSignal(w.gain != nil && w.gain.migrate)
	ui.Checkbox(track, "计算每首的增益与峰值")
	ui.Checkbox(album, "将所选曲目作为一张完整专辑计算").Disabled(func() bool { return len(w.ids) < 2 }).
		Tooltip("版本冲突、已知缺轨或有文件测量失败时，停止计算整专增益")
	ui.Show(album.Get, func() {
		ui.Text("请选齐所有碟片和曲目，包括第 0 轨。").Style(caption)
	})
	ui.Checkbox(migrate, "Opus 改用 R128，移除对应的旧 ReplayGain").
		Tooltip("默认保留旧值。两套增益同时存在时，需在预览中逐首确认。")
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("audio-lines", "测量并预览", func() {
			decoder, err := analysis.Decoder()
			if err != nil {
				a.notice(err)
				return
			}
			req := &gainRequest{migrate: migrate.Peek(), track: track.Peek(), album: album.Peek(), measure: func(ctx context.Context, path string) (*analysis.Loudness, error) {
				result, err := analysis.Measure(ctx, decoder, path, false, true)
				return result.Loudness, err
			}}
			w.gain = req
			a.organizer.Set(nil)
			a.preparePlan(planOptions{mode: gainMode, ids: w.ids, gain: req, returnTo: w})
		}, func() bool { return !track.Get() && !album.Get() })
	})
}

func gainFormat(r media.Record) string {
	if strings.EqualFold(r.Codec, "opus") && (r.Format == "OGG" || r.Format == "OGA") {
		return "OPUS"
	}
	return r.Format
}

func gainValues(format, scope string, lu, peak float64) media.Tags {
	// RFC 7845 defines Opus gains relative to -23 LUFS in signed Q7.8.
	if strings.EqualFold(format, "opus") {
		return media.Tags{"R128_" + scope + "_GAIN": {strconv.Itoa(int(math.Round((-23 - lu) * 256)))}}
	}
	prefix := "REPLAYGAIN_" + scope
	return media.Tags{prefix + "_GAIN": {fmt.Sprintf("%+.2f dB", -18-lu)}, prefix + "_PEAK": {fmt.Sprintf("%.8f", peak)}}
}

type gainState struct {
	meter                             analysis.AlbumMeter
	album, artist, mb, discogs, group string
	total                             int
	discs                             map[int]*gainDisc
}
type gainDisc struct {
	count, total int
	tracks       map[int]bool
}

func (s *gainState) include(t media.Tags) error {
	ids := match.EditionOf(t)
	if ids.Ambiguous {
		return errors.New("存在多个发行标识，请核对后再计算整专响度")
	}
	for _, item := range []struct {
		field *string
		value string
	}{{&s.album, t.First("ALBUM")}, {&s.artist, t.First("ALBUMARTIST")}, {&s.mb, ids.Release}, {&s.discogs, ids.Discogs}, {&s.group, ids.Group}} {
		v := strings.TrimSpace(item.value)
		if v != "" && *item.field != "" && !strings.EqualFold(*item.field, v) {
			return errors.New("选区包含不同专辑或发行版本，请分开测量")
		}
		if v != "" {
			*item.field = v
		}
	}
	pair := func(name, alias string, optional bool) (int, int, bool) {
		k, total := name+"NUMBER", name+"TOTAL"
		a, b := t.First(k), t.First(total)
		if v := t.First(alias); v != "" {
			if b != "" && b != v || len(t[alias]) > 1 {
				return 0, 0, false
			}
			b = v
		}
		if t.ConflictingValue(k) || t.ConflictingValue(total) {
			return 0, 0, false
		}
		if a == "" {
			if optional && b == "" {
				return -1, 0, true
			}
			if optional {
				return 0, 0, false
			}
			a = "1"
		}
		return organize.Ordinal(a, b, optional)
	}
	disc, dt, dok := pair("DISC", "TOTALDISCS", false)
	track, tt, tok := pair("TRACK", "TOTALTRACKS", true)
	if !dok || !tok {
		return errors.New("碟号、轨号或总数无效，请核对后再计算整专响度")
	}
	if s.discs == nil {
		s.discs = map[int]*gainDisc{}
	}
	d := s.discs[disc]
	if d == nil {
		d = &gainDisc{tracks: map[int]bool{}}
		s.discs[disc] = d
	}
	if dt > 0 && s.total > 0 && s.total != dt || tt > 0 && d.total > 0 && d.total != tt {
		return errors.New("碟片或曲目总数有冲突")
	}
	s.total = max(s.total, dt)
	d.total = max(d.total, tt)
	if track >= 0 {
		if d.tracks[track] {
			return fmt.Errorf("第 %d 碟第 %d 轨重复", disc, track)
		}
		d.tracks[track] = true
	}
	d.count++
	return nil
}
func (s *gainState) complete() error {
	if s.total > 0 && len(s.discs) != s.total {
		return errors.New("碟片数量与标签不符，请选齐整张专辑")
	}
	for disc, d := range s.discs {
		if disc > len(s.discs) || d.total > 0 && d.count != d.total {
			return fmt.Errorf("第 %d 碟选区不完整，请核对曲数和碟号", disc)
		}
		end := d.count
		if d.tracks[0] {
			end--
		}
		if len(d.tracks) > 0 && len(d.tracks) != d.count {
			return fmt.Errorf("第 %d 碟有部分文件缺轨号", disc)
		}
		for k := range d.tracks {
			if k > end {
				return fmt.Errorf("第 %d 碟轨号不连续，请核对选区", disc)
			}
		}
	}
	return nil
}

func (b *localPlan) measureGain(ctx context.Context, row *planFile, local media.Record) error {
	req := b.opt.gain
	if b.gains == nil {
		b.gains = new(gainState)
	}
	if req.album {
		if err := b.gains.include(local.Tags); err != nil {
			return err
		}
	}
	loud, err := req.measure(ctx, local.Path)
	if err != nil {
		return err
	}
	if stamp, err := media.FileStamp(local.Path); err != nil || stamp != local.Stamp {
		return media.ErrChanged
	}
	if err := b.gains.meter.Add(loud); err != nil {
		return err
	}
	row.note = fmt.Sprintf("单曲 %.1f LUFS · 真峰值 %.2f dBTP", loud.Integrated, 20*math.Log10(loud.Peak))
	if req.track {
		v := gainValues(gainFormat(local), "TRACK", loud.Integrated, loud.Peak)
		if !req.album {
			req.reviewOpus(row, local, v)
		}
		row.proposal, err = organize.CellPatch(local.Tags, v, false)
		b.budget -= previewTagBytes(row.proposal.Tags)
	}
	return err
}
func (b *localPlan) finishGain() error {
	if b.opt.gain == nil || !b.opt.gain.album {
		return nil
	}
	for _, r := range b.rows {
		if r.problem != "" {
			return fmt.Errorf("整专测量未完成 · %s · %s", r.original.DisplayTitle(), r.problem)
		}
	}
	if b.gains == nil {
		return errors.New("没有完成测量的曲目")
	}
	if err := b.gains.complete(); err != nil {
		return err
	}
	lu, peak, err := b.gains.meter.Result()
	if err != nil {
		return err
	}
	for i := range b.rows {
		row := &b.rows[i]
		local := row.local()
		v := gainValues(gainFormat(local), "ALBUM", lu, peak)
		for k, vs := range row.proposal.Tags {
			v[k] = vs
		}
		b.opt.gain.reviewOpus(row, local, v)
		row.proposal, err = organize.CellPatch(local.Tags, v, false)
		if err != nil {
			return err
		}
		row.note += fmt.Sprintf(" · 整专 %.1f LUFS · %d 首", lu, len(b.rows))
		row.selected = row.ready() && row.caution == ""
		b.budget -= previewTagBytes(v)
		if b.budget < 0 {
			return errPreviewLimit
		}
	}
	return nil
}

func (g *gainRequest) reviewOpus(row *planFile, r media.Record, next media.Tags) {
	if !strings.EqualFold(gainFormat(r), "opus") {
		return
	}
	for _, scope := range []string{"TRACK", "ALBUM"} {
		dest := "R128_" + scope + "_GAIN"
		_, measured := next[dest]
		if !measured && scope == "TRACK" && g.track && r.Tags.First(dest) != "" {
			// An identical track gain was already removed by CellPatch.
			measured = true
		}
		for _, k := range []string{"REPLAYGAIN_" + scope + "_GAIN", "REPLAYGAIN_" + scope + "_PEAK", "REPLAYGAIN_" + scope + "_RANGE"} {
			if len(r.Tags[k]) == 0 {
				continue
			}
			row.note += " · " + fieldName(k) + " " + r.Tags.First(k)
			if measured && g.migrate {
				next[k] = nil
				if row.gainTargets == nil {
					row.gainTargets = map[string]string{}
				}
				row.gainTargets[k] = dest
			} else {
				row.caution = "保留旧 ReplayGain 会与 R128 并存，请核对或返回迁移相应范围"
			}
		}
	}
}
