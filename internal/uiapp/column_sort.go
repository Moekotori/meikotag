package uiapp

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type fieldRank struct {
	id           int64
	value        string
	disc, number float64
	empty        bool
}

func (src fieldSource) orderByField(ctx context.Context, ids library.Order, k string, desc bool, progress func(int, int)) (library.Order, error) {
	if ids.Len() < 2 {
		return ids, nil
	}
	if progress != nil {
		progress(0, ids.Len())
	}
	numeric := false
	switch k {
	case "TRACKNUMBER", "DISCNUMBER", "BPM", "DISCTOTAL", "TRACKTOTAL", "@RATE", "@BITS", "@KBPS", "@SIZE", "@TIME":
		numeric = true
	}
	budget := 128 << 20
	ranks := make([]fieldRank, 0, min(4096, ids.Len()))
	err := src.walk(ctx, ids, organize.NeedsTags(k), func(t media.Summary, tags media.Tags, readErr error) error {
		r := fieldRank{id: t.ID, empty: true}
		if readErr == nil {
			v := strings.Join(organize.Values(t, tags, k), " / ")
			if numeric {
				n, ok := organize.NumericValue(k, v)
				r.number, r.empty = n, !ok
				if k == "TRACKNUMBER" {
					r.disc, _ = organize.NumericValue("DISCNUMBER", tags.First("DISCNUMBER"))
					if r.disc <= 0 {
						r.disc = 1
					}
				}
			} else {
				r.value = strings.ToLower(v)
				r.empty = v == ""
			}
		}
		budget -= 64 + len(r.value)
		if budget < 0 {
			return errors.New("排序内容过大，请先缩小筛选范围")
		}
		ranks = append(ranks, r)
		if progress != nil {
			progress(len(ranks), ids.Len())
		}
		return nil
	})
	if err != nil {
		return library.Order{}, err
	}
	slices.SortStableFunc(ranks, func(a, b fieldRank) int {
		if a.empty != b.empty {
			if a.empty {
				return 1
			}
			return -1
		}
		if desc {
			a, b = b, a
		}
		if numeric {
			if a.disc != b.disc {
				return cmp.Compare(a.disc, b.disc)
			}
			return cmp.Compare(a.number, b.number)
		}
		return strings.Compare(a.value, b.value)
	})
	out := make([]int64, len(ranks))
	for i, r := range ranks {
		out[i] = r.id
	}
	return library.IDs(out), ctx.Err()
}
