package match

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"meikotag/internal/media"
)

// A blank route asks for the best available source in that category.
// Explicit choices never silently fall back to an unrelated provider.
type Routes struct{ Tags, Lyrics, Cover string }

func (v Routes) source(scope string) string {
	switch scope {
	case OnlyTags:
		return v.Tags
	case OnlyLyrics:
		return v.Lyrics
	case OnlyCover:
		return v.Cover
	}
	return ""
}
func (v Routes) categories(scope string) []string {
	if scope == TagsAndCover {
		return []string{OnlyTags, OnlyCover}
	}
	if scope != All {
		return []string{scope}
	}
	return []string{OnlyTags, OnlyLyrics, OnlyCover}
}
func supports(src, scope string, opt Options) bool {
	switch scope {
	case OnlyTags:
		return src != LRCLib
	case OnlyLyrics:
		return src == NetEase || src == QQ || src == LRCLib || src == ITunes && opt.AMLL
	case OnlyCover:
		return src != LRCLib
	}
	return true
}
func (v Routes) permits(src, scope string, opt Options) bool {
	for _, kind := range v.categories(scope) {
		if supports(src, kind, opt) && (v.source(kind) == "" || v.source(kind) == src) {
			return true
		}
	}
	return false
}
func sameRecording(a, b Candidate) bool {
	return canonical(a.Title) == canonical(b.Title) && canonical(a.Artist) == canonical(b.Artist) &&
		a.Millis > 0 && b.Millis > 0 && a.Millis-b.Millis <= 2500 && b.Millis-a.Millis <= 2500 &&
		(a.ISRC == "" || b.ISRC == "" || canonical(a.ISRC) == canonical(b.ISRC)) &&
		(a.Album == "" || b.Album == "" || canonical(a.Album) == canonical(b.Album)) && !variant(a.Title, b.Title)
}
func (v Routes) pick(list []Candidate, scope string, opt Options, threshold int) (map[string]Candidate, string) {
	chosen := map[string]Candidate{}
	for _, kind := range v.categories(scope) {
		src := v.source(kind)
		var pool []Candidate
		for _, c := range list {
			if (src == "" || src == c.Source) && supports(c.Source, kind, opt) {
				pool = append(pool, c)
			}
		}
		x, reason := Automatic(pool, threshold, kind == OnlyLyrics)
		if reason != "" {
			if src != "" {
				return nil, src + " · " + reason
			}
			if len(pool) == 0 {
				continue
			}
			return nil, reason
		}
		for _, other := range chosen {
			if !sameRecording(other, x) {
				return nil, "不同来源的录音或发行版本冲突，请手选"
			}
		}
		chosen[kind] = x
	}
	if len(chosen) == 0 {
		return nil, "没有符合条件的来源"
	}
	return chosen, ""
}

// RoutedPatch is used only after the user has explicitly requested separate
// sources. Every contributing candidate must meet the normal safety gates.
func (c *Client) RoutedPatch(ctx context.Context, r media.Record, results Result, scope string, opt Options, threshold int, emptyOnly bool) (media.Patch, string, error) {
	out := media.Patch{Tags: media.Tags{}}
	picks, reason := opt.Routes.pick(results.List, scope, opt, threshold)
	if reason != "" {
		return out, reason, nil
	}
	var notes []string
	for _, kind := range opt.Routes.categories(scope) {
		x, ok := picks[kind]
		if !ok {
			continue
		}
		if emptyOnly && (kind == OnlyCover && r.HasCover || kind == OnlyLyrics && scope == OnlyLyrics && r.HasLyrics) {
			continue
		}
		d := c.ResolveWith(ctx, x, kind, opt)
		if ctx.Err() != nil {
			return out, "", ctx.Err()
		}
		p := d.ForTrack(kind, r, emptyOnly)
		maps.Copy(out.Tags, p.Tags)
		if p.ChangeCover {
			out.Cover = p.Cover
			out.ChangeCover = true
		}
		label := map[string]string{OnlyTags: "标签", OnlyLyrics: "歌词", OnlyCover: "封面"}[kind]
		notes = append(notes, fmt.Sprintf("%s %s %d%%", label, x.Source, x.Score.Total))
		notes = append(notes, d.Problems...)
	}
	return out, strings.Join(notes, " · "), nil
}
