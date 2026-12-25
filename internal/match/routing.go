package match

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"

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
		return !opt.SkipCover && src != LRCLib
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
	return a.Edition().Conflict(b.Edition(), false) == "" && sameCredits(a.Query, b.Query) &&
		a.Millis > 0 && b.Millis > 0 && a.Millis-b.Millis <= 2500 && b.Millis-a.Millis <= 2500 &&
		(a.ISRC == "" || b.ISRC == "" || canonical(a.ISRC) == canonical(b.ISRC)) &&
		(a.Album == "" || b.Album == "" || canonical(a.Album) == canonical(b.Album)) && !variant(a.Title, b.Title)
}
func (v Routes) pick(list []Candidate, scope string, opt Options, threshold int) (map[string]Candidate, string) {
	chosen := map[string]Candidate{}
	for _, kind := range v.categories(scope) {
		if kind == OnlyCover && opt.SkipCover {
			continue
		}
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

type RoutedProposal struct {
	Patch         media.Patch
	Note, Missing string
	Approved      bool
}

func (c *Client) RoutedPatch(ctx context.Context, r media.Record, results Result, scope string, opt Options, threshold int, emptyOnly bool) (media.Patch, string, error) {
	p, e := c.ProposeRouted(ctx, r, results, scope, opt, threshold, emptyOnly)
	return p.Patch, p.Note, e
}

// ProposeRouted is used only after the user has explicitly requested separate
// sources. Every contributing candidate must meet the normal safety gates.
func (c *Client) ProposeRouted(ctx context.Context, r media.Record, results Result, scope string, opt Options, threshold int, emptyOnly bool) (RoutedProposal, error) {
	var missing []string
	out := media.Patch{Tags: media.Tags{}}
	scope, opt = opt.ForFill(scope, r, emptyOnly)
	// A working tags provider can mask an outage on the selected lyrics
	// or artwork provider. Keep the item retryable, without changing routes.
	for _, report := range results.Reports {
		if report.Error == "" || report.Count != 0 {
			continue
		}
		for _, kind := range opt.Routes.categories(scope) {
			if report.Name != "" && opt.Routes.source(kind) == report.Name && supports(report.Name, kind, opt) {
				return RoutedProposal{}, fmt.Errorf("%s · %s", report.Name, report.Error)
			}
		}
	}
	picks, reason := opt.Routes.pick(results.List, scope, opt, threshold)
	if reason != "" {
		return RoutedProposal{Note: reason}, nil
	}
	if emptyOnly && Covered(scope, r) {
		// A forced search still checks the chosen recording, but need not
		// download content the user explicitly protected.
		return RoutedProposal{Patch: out, Approved: true}, nil
	}
	// Resolving cover art already loads the recording's album metadata.
	// Reuse that result for tags when both routes chose this exact item.
	tags, hasTags := picks[OnlyTags]
	cover, hasCover := picks[OnlyCover]
	shared := hasTags && hasCover && tags.Source == cover.Source && tags.ID == cover.ID
	kinds := opt.Routes.categories(scope)
	resultsByKind := make(map[string]*Resolved, len(picks))
	var wg sync.WaitGroup
	for _, kind := range kinds {
		x, ok := picks[kind]
		if !ok || shared && kind == OnlyTags {
			continue
		}
		d := new(Resolved)
		resultsByKind[kind] = d
		wg.Go(func() { *d = c.ResolveWith(ctx, x, kind, opt) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return RoutedProposal{}, err
	}
	if shared {
		d := resultsByKind[OnlyCover]
		resultsByKind[OnlyTags] = &Resolved{Candidate: d.Candidate, detailProblem: d.detailProblem}
	}
	var notes []string
	for _, kind := range kinds {
		if emptyOnly && Covered(kind, r) {
			continue
		}
		result, ok := resultsByKind[kind]
		if !ok {
			if m := (Resolved{}).Missing(kind, r, emptyOnly); m != "" {
				missing = append(missing, m)
			}
			continue
		}
		d := *result
		if ctx.Err() != nil {
			return RoutedProposal{}, ctx.Err()
		}
		if opt.Routes.source(kind) == "" {
			d = c.Complete(ctx, d, results.List, kind, threshold, r, emptyOnly)
			if d.ambiguousFallback {
				return RoutedProposal{Note: supplementConflict}, nil
			}
			// A replacement for an unpinned category must still agree with
			// every other selected source, including earlier replacements.
			if picked := picks[kind]; picked.ID != d.Candidate.ID || picked.Source != d.Candidate.Source {
				for other, peer := range picks {
					if other != kind && !sameRecording(peer, d.Candidate) {
						return RoutedProposal{Note: supplementConflict}, nil
					}
				}
				picks[kind] = d.Candidate
			}
		}
		if m := d.Missing(kind, r, emptyOnly); m != "" && !(kind == OnlyLyrics && d.WordSource == AMLL && d.Candidate.WordLyrics != "") {
			missing = append(missing, m)
		}
		p := d.ForTrack(kind, r, emptyOnly)
		maps.Copy(out.Tags, p.Tags)
		if p.ChangeCover {
			out.Cover = p.Cover
			out.ChangeCover = true
		}
		label := map[string]string{OnlyTags: "标签", OnlyLyrics: "歌词", OnlyCover: "封面"}[kind]
		notes = append(notes, fmt.Sprintf("%s %s %d%%", label, d.SourceLabel(), d.Candidate.Score.Total))
		notes = append(notes, d.Problems...)
	}
	return RoutedProposal{Patch: out, Note: strings.Join(notes, " · "), Missing: strings.Join(missing, "、"), Approved: true}, nil
}
