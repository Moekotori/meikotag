package uiapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"meikotag/internal/analysis"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const localPrintMode = "离线指纹查重"

func (r *collectionReport) comparePrints(ctx context.Context, db *library.Store, opt collectionOptions, budget int, tick func(string, int), skip func(string, error)) error {
	var index analysis.LocalIndex
	var prints [][]uint32
	var seed []uint32
	if opt.seed == 0 {
		prints = make([][]uint32, len(r.songs))
	}
	if opt.seed != 0 && r.songs[0].ID != opt.seed {
		return errors.New("无法核对参考曲目，请重新选择")
	}
	decode := opt.extract
	if decode == nil {
		decode = analysis.LocalFingerprint
	}
	type pair struct {
		a, b  int
		score float64
	}
	var hits []pair
	for i, song := range r.songs {
		if err := ctx.Err(); err != nil {
			return err
		}
		tick("正在核对指纹", i+1)
		words, e := db.CachedPrint(ctx, song.Summary)
		if e != nil {
			return e
		}
		cached := analysis.UsableFingerprint(words)
		if !cached {
			words, e = decode(ctx, song.Path)
		}
		if e == nil {
			if st, err := media.FileStamp(song.Path); err != nil || st != song.Stamp {
				e = media.ErrChanged
			}
		}
		if e == nil && !analysis.UsableFingerprint(words) {
			e = errors.New("音频变化不足")
		}
		if e != nil {
			if opt.seed != 0 && i == 0 {
				return fmt.Errorf("参考曲目 · %w", e)
			}
			skip(song.Path, e)
			continue
		}
		if cached {
			r.cached++
		} else if e = db.CachePrint(ctx, song.Summary, words); e != nil {
			return e
		}
		r.measured++
		if opt.seed != 0 {
			if i == 0 {
				seed = words
				continue
			}
			if score := analysis.FingerprintSimilarity(seed, words); score >= .79 {
				hits = append(hits, pair{0, i, score})
			}
			continue
		}
		budget -= len(words)*4 + 2400
		if budget < 0 {
			return errors.New("本次指纹索引超出预览预算，请按目录分批，或使用当前曲目对全库查找")
		}
		prints[i] = words
		best := pair{}
		for _, j := range index.CandidatesAndAdd(i, words) {
			if score := analysis.FingerprintSimilarity(prints[j], words); score >= .79 && score > best.score {
				best = pair{j, i, score}
			}
		}
		if best.score > 0 {
			hits = append(hits, best)
		}
	}
	if r.measured == 0 {
		return fmt.Errorf("没有可用指纹。%s", r.firstError)
	}
	slices.SortStableFunc(hits, func(a, b pair) int { return cmp.Compare(b.score, a.score) })
	for _, v := range hits {
		r.findings = append(r.findings, organize.AcousticFinding(r.songs[v.a], r.songs[v.b], v.a, v.b, v.score))
	}
	return ctx.Err()
}
