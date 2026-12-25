package match

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"meikotag/internal/media"
)

type preferencesKey struct{}

func WithOptions(ctx context.Context, opt Options) context.Context {
	return context.WithValue(ctx, preferencesKey{}, opt)
}
func batchOptions(ctx context.Context) Options {
	opt, _ := ctx.Value(preferencesKey{}).(Options)
	return opt
}

// Keep only the original query and which sources have not been tried.
// An exact recording match does not guarantee the requested assets exist.
type deferredSearch struct {
	query          Query
	lyrics, brainz bool
}

// SearchBatch starts with sources that carry the requested data. A perfect,
// corroborated recording need not queue behind the slowest catalog. Ambiguous
// or weaker matches still get the full set before any automatic write.
func (c *Client) SearchBatch(ctx context.Context, q Query, scope string, threshold int) Result {
	if strings.TrimSpace(q.Title) == "" || utf8.RuneCountInString(q.Title)+utf8.RuneCountInString(q.Artist) > 512 {
		return c.Search(ctx, q, scope, nil)
	}
	opt := batchOptions(ctx)
	goal := searchGoal{scope, Threshold(threshold)}
	if opt.Routes != (Routes{}) {
		return c.searchProviders(ctx, q, c.providers(scope, opt), opt, goal, nil, nil)
	}
	wantsLyrics := scope == All || scope == OnlyLyrics
	full := q.Artist != "" && q.Album != "" && q.Millis > 0 && q.ISRC == "" && !q.FromName
	providers := map[string]provider{NetEase: c.netease}
	if opt.QQ {
		providers[QQ] = c.qq
	}
	if wantsLyrics && !full {
		providers[LRCLib] = c.lrclib
	}
	if (q.ISRC != "" || q.IDs.Group != "" || q.IDs.Release != "" || q.IDs.Track != "" || q.IDs.Recording != "") && scope != OnlyLyrics {
		providers[MusicBrainz] = c.brainz
	}
	r := c.searchProviders(ctx, q, providers, opt, goal, nil, nil)
	if ctx.Err() != nil {
		return r
	}
	best, reason := Automatic(r.List, threshold, scope == OnlyLyrics)
	if reason == "" && best.Score.Total == 100 && best.Source != LRCLib {
		verified := best.Score.ExactISRC
		if best.Score.Title == 100 && best.Score.Artist == 100 && best.Score.Duration == 100 && q.ISRC == "" {
			verified = best.Score.Album == 100
			if !verified && best.Album != "" && q.Album == "" {
				// No local album. Require the same release from two catalogs.
				for _, other := range r.List {
					if other.Source != best.Source && other.Score.Total == 100 && canonical(other.Album) == canonical(best.Album) && fallbackRecording(best, other, threshold) {
						verified = true
						break
					}
				}
			}
		}
		if verified {
			laterLyrics := wantsLyrics && providers[LRCLib] == nil
			laterCover := !opt.SkipCover && (scope == All || scope == OnlyCover || scope == TagsAndCover)
			if laterLyrics || laterCover {
				r.List[0].deferred = &deferredSearch{query: q, lyrics: laterLyrics, brainz: providers[MusicBrainz] == nil}
			}
			return r
		}
	}
	extra := map[string]provider{}
	if wantsLyrics && providers[LRCLib] == nil {
		extra[LRCLib] = c.lrclib
	}
	if providers[MusicBrainz] == nil && scope != OnlyLyrics {
		extra[MusicBrainz] = c.brainz
	}
	if scope == All || scope == TagsAndCover || scope == OnlyTags || scope == OnlyCover || scope == OnlyLyrics && opt.AMLL {
		extra[ITunes] = c.itunes
	}
	if len(extra) > 0 {
		more := c.searchProviders(ctx, q, extra, opt, goal, nil, nil)
		r.List = append(r.List, more.List...)
		r.Problems = append(r.Problems, more.Problems...)
		r.Finished += more.Finished
		r.Total += more.Total
		r.Reports = append(r.Reports, more.Reports...)
		sortScored(r.List)
	}
	return r
}

func fallbackRecording(a, b Candidate, threshold int) bool {
	return canSupplement(a, b, threshold, false)
}

func canSupplement(a, b Candidate, threshold int, lyricsOnly bool) bool {
	if a.Edition().Conflict(b.Edition(), lyricsOnly) != "" || !b.Score.Accepts(threshold, lyricsOnly) || b.Score.Duration < 85 || a.Millis <= 0 || b.Millis <= 0 || math.Abs(float64(a.Millis-b.Millis)) > 2000 {
		return false
	}
	if !sameCredits(a.Query, b.Query) || variant(a.Title, b.Title) {
		return false
	}
	if a.ISRC != "" && b.ISRC != "" && canonical(a.ISRC) != canonical(b.ISRC) {
		return false
	}
	if a.Album != "" && b.Album != "" && canonical(a.Album) != canonical(b.Album) && !(lyricsOnly && a.Score.ExactISRC && b.Score.ExactISRC) {
		return false
	}
	return true
}

func hasAllLyrics(t media.Tags) bool {
	for _, key := range []string{"LYRICS", "LYRICS:TRANSLATION", "LYRICS:ROMANIZATION", "LYRICS:WORD"} {
		if len(t[key]) == 0 {
			return false
		}
	}
	return true
}
func Covered(scope string, track media.Record) bool {
	return scope == OnlyCover && track.HasCover || scope == OnlyLyrics && hasAllLyrics(track.Tags)
}

// Narrow this track's work before choosing providers. An unused, explicitly
// routed source must neither delay nor veto a fill for the remaining fields.
func (opt Options) ForFill(scope string, r media.Record, emptyOnly bool) (string, Options) {
	if !emptyOnly {
		return scope, opt
	}
	if scope == All && hasAllLyrics(r.Tags) {
		scope = TagsAndCover
		opt.Routes.Lyrics = ""
	}
	if r.HasCover && (scope == All || scope == TagsAndCover) {
		opt.SkipCover = true
		opt.Routes.Cover = ""
		if scope == TagsAndCover {
			scope = OnlyTags
		}
	}
	return scope, opt
}

func (c *Client) ResolveBatch(ctx context.Context, list []Candidate, scope string, threshold int, local media.Record, emptyOnly bool) (Resolved, string) {
	w, reason := Automatic(list, threshold, scope == OnlyLyrics)
	if reason != "" {
		return Resolved{}, reason
	}
	var words *Candidate
	if scope == All && w.Source == LRCLib {
		// LRCLIB identifies the lyrics. Its search labels are not a
		// substitute for tag details from a verified catalog.
		choices, ok := chooseSupplements(w, list, threshold, supplementNeeds{tags: true})
		if !ok {
			return Resolved{}, supplementConflict
		}
		if choices.tags != nil {
			// Keep the approved lyrics when borrowing a different catalog's
			// tags. The latter might also offer lower-ranked lyrics.
			words = &list[0]
			w = *choices.tags
		} else {
			w.Tags = nil
		}
	}
	d := c.resolve(ctx, w, scope, words != nil || emptyOnly && hasAllLyrics(local.Tags), emptyOnly && local.HasCover)
	if words != nil {
		d.useLyrics(*words)
	}
	d = c.Complete(ctx, d, list, scope, threshold, local, emptyOnly)
	if d.ambiguousFallback {
		return Resolved{}, supplementConflict
	}
	// An exact primary search only deferred secondary lookups. If the
	// requested content is absent, recover it under the same confidence rules.
	if w.deferred != nil && ctx.Err() == nil {
		lyr, art := d.NeedsFallback(scope, local, emptyOnly)
		extra := map[string]provider{}
		if lyr && w.deferred.lyrics {
			extra[LRCLib] = c.lrclib
		}
		if art {
			extra[ITunes] = c.itunes
			if w.deferred.brainz {
				extra[MusicBrainz] = c.brainz
			}
		}
		if len(extra) > 0 {
			goal := searchGoal{scope, Threshold(threshold)}
			fallback := c.searchProviders(ctx, w.deferred.query, extra, batchOptions(ctx), goal, nil, nil)
			d = c.Complete(ctx, d, fallback.List, scope, threshold, local, emptyOnly)
			if d.ambiguousFallback {
				return Resolved{}, supplementConflict
			}
			d.Problems = append(d.Problems, fallback.Problems...)
		}
	}
	return c.augment(ctx, d, scope, batchOptions(ctx)), ""
}

func (d Resolved) NeedsFallback(scope string, local media.Record, emptyOnly bool) (lyrics, cover bool) {
	lyrics = (scope == OnlyLyrics || scope == All) && strings.TrimSpace(d.Candidate.Lyrics) == "" && (!emptyOnly || local.Tags.First("LYRICS") == "")
	cover = (scope == OnlyCover || scope == All || scope == TagsAndCover) && len(d.Cover) == 0 && (!emptyOnly || !local.HasCover)
	return
}

// Complete only runs after Automatic has approved the winner. Do not
// combine different editions or carry a translation across lyric sources.
func (c *Client) Complete(ctx context.Context, d Resolved, list []Candidate, scope string, threshold int, local media.Record, emptyOnly bool) Resolved {
	needsLyric, needsCover := d.NeedsFallback(scope, local, emptyOnly)
	choices, ok := chooseSupplements(d.Candidate, list, threshold, supplementNeeds{lyrics: needsLyric, cover: needsCover})
	if !ok {
		d.ambiguousFallback = true
		d.Problems = append(d.Problems, supplementConflict)
		return d
	}
	// Keep at most three secondary requests. Leave room for a missing
	// cover even if the first two lyric providers returned no words.
	remaining := len(choices.lyrics)
	for _, alt := range choices.lyrics {
		if alt == nil || ctx.Err() != nil || remaining == 1 && choices.covers[0] != nil {
			break
		}
		remaining--
		other := c.Resolve(ctx, *alt, OnlyLyrics)
		v := other.Candidate
		if strings.TrimSpace(v.Lyrics) == "" {
			continue
		}
		if scope == OnlyLyrics {
			return other
		}
		d.useLyrics(v)
		break
	}
	if v := choices.readyLyrics; v != nil && ctx.Err() == nil && strings.TrimSpace(d.Candidate.Lyrics) == "" {
		if scope == OnlyLyrics {
			return c.Resolve(ctx, *v, OnlyLyrics)
		}
		d.useLyrics(*v)
	}
	for _, alt := range choices.covers {
		if alt == nil || ctx.Err() != nil || remaining == 0 {
			break
		}
		remaining--
		other := c.Resolve(ctx, *alt, OnlyCover)
		if len(other.Cover) == 0 {
			continue
		}
		if scope == OnlyCover {
			return other
		}
		d.Cover = other.Cover
		d.CoverFrom = alt.Source
		d.clearProblem(d.coverProblem)
		d.coverProblem = ""
		break
	}
	return d
}

func (d *Resolved) useLyrics(v Candidate) {
	d.Candidate.Lyrics, d.Candidate.Translation = v.Lyrics, v.Translation
	d.Candidate.Romanization, d.Candidate.WordLyrics = v.Romanization, v.WordLyrics
	d.LyricsFrom = v.Source
	d.clearProblem(d.lyricProblem)
	d.lyricProblem = ""
}

func (d Resolved) SourceLabel() string {
	text := d.Candidate.Source
	if d.LyricsFrom != "" {
		text += " · 歌词 " + d.LyricsFrom
	}
	if d.CoverFrom != "" {
		text += " · 封面 " + d.CoverFrom
	}
	return text
}

func (d *Resolved) clearProblem(msg string) {
	if msg == "" {
		return
	}
	for i, s := range d.Problems {
		if s == msg {
			d.Problems = append(d.Problems[:i:i], d.Problems[i+1:]...)
			return
		}
	}
}

// A partial response is useful to write, but never earns a completion
// checkpoint for the missing scope. A later retry can fill the remainder.
func (d Resolved) Missing(scope string, local media.Record, emptyOnly bool) string {
	var missing []string
	// Single-song automatic mode can also return the lyrics search hit
	// directly for All, with just its search labels in Candidate.Tags.
	needTags := scope == OnlyTags || scope == All || scope == TagsAndCover
	if needTags && (d.detailProblem != "" || len(d.Candidate.Tags) == 0 || scope == All && d.Candidate.Source == LRCLib) {
		missing = append(missing, "标签详情")
	}
	lyrics, art := d.NeedsFallback(scope, local, emptyOnly)
	if lyrics {
		missing = append(missing, "歌词")
	}
	if art {
		missing = append(missing, "封面")
	}
	return strings.Join(missing, "、")
}
