package match

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"

	"meikotag/internal/media"
)

// SearchBatch starts with sources that carry the requested data. A perfect,
// corroborated recording need not queue behind the slowest catalog. Ambiguous
// or weaker matches still get the full set before any automatic write.
func (c *Client) SearchBatch(ctx context.Context, q Query, scope string, threshold int) Result {
	if scope == OnlyLyrics || strings.TrimSpace(q.Title) == "" || utf8.RuneCountInString(q.Title+q.Artist) > 512 {
		return c.Search(ctx, q, scope, nil)
	}
	providers := map[string]provider{NetEase: c.netease}
	if scope == All {
		providers[LRCLib] = c.lrclib
	}
	if q.ISRC != "" {
		providers[MusicBrainz] = c.brainz
	}
	r := c.search(ctx, q, providers, nil)
	if ctx.Err() != nil {
		return r
	}
	best, reason := Automatic(r.List, threshold, false)
	if reason == "" && best.Score.Total == 100 && best.Source != LRCLib && (best.Score.ExactISRC ||
		best.Score.Title == 100 && best.Score.Artist == 100 && best.Score.Duration == 100 && best.Score.Album == 100 && q.ISRC == "") {
		return r
	}
	extra := map[string]provider{}
	if providers[MusicBrainz] == nil {
		extra[MusicBrainz] = c.brainz
	}
	if scope == All || scope == OnlyTags {
		extra[ITunes] = c.itunes
	}
	if len(extra) > 0 {
		more := c.search(ctx, q, extra, nil)
		r.List = append(r.List, more.List...)
		r.Problems = append(r.Problems, more.Problems...)
		r.Finished += more.Finished
		r.Total += more.Total
		Rank(q, r.List)
	}
	return r
}

func sameRecording(a, b Candidate, threshold int) bool {
	if b.Score.Warning != "" || b.Score.Total < max(90, threshold) || b.Score.Duration < 85 || a.Millis <= 0 || b.Millis <= 0 || math.Abs(float64(a.Millis-b.Millis)) > 2000 {
		return false
	}
	if canonical(a.Title) != canonical(b.Title) || canonical(a.Artist) != canonical(b.Artist) {
		return false
	}
	if a.ISRC != "" && b.ISRC != "" && canonical(a.ISRC) != canonical(b.ISRC) {
		return false
	}
	if a.Album != "" && b.Album != "" && canonical(a.Album) != canonical(b.Album) && !(a.Score.ExactISRC && b.Score.ExactISRC) {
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

func (c *Client) ResolveBatch(ctx context.Context, list []Candidate, scope string, threshold int, local media.Record, emptyOnly bool) (Resolved, string) {
	w, reason := Automatic(list, threshold, scope == OnlyLyrics)
	if reason != "" {
		return Resolved{}, reason
	}
	d := c.resolve(ctx, w, scope, emptyOnly && hasAllLyrics(local.Tags), emptyOnly && local.HasCover)
	return c.Complete(ctx, d, list, scope, threshold, local, emptyOnly), ""
}

func (d Resolved) NeedsFallback(scope string, local media.Record, emptyOnly bool) (lyrics, cover bool) {
	lyrics = (scope == OnlyLyrics || scope == All) && strings.TrimSpace(d.Candidate.Lyrics) == "" && (!emptyOnly || local.Tags.First("LYRICS") == "")
	cover = (scope == OnlyCover || scope == All) && len(d.Cover) == 0 && (!emptyOnly || !local.HasCover)
	return
}

// Complete only runs after Automatic has approved the winner. Do not
// combine different editions or carry a translation across lyric sources.
func (c *Client) Complete(ctx context.Context, d Resolved, list []Candidate, scope string, threshold int, local media.Record, emptyOnly bool) Resolved {
	original := d.Candidate
	needsLyric, needsCover := d.NeedsFallback(scope, local, emptyOnly)
	attempts := 0
	for _, alt := range list {
		if ctx.Err() != nil || attempts >= 3 || (!needsLyric && !needsCover) {
			break
		}
		if (alt.Source == original.Source && alt.ID == original.ID) || !sameRecording(original, alt, threshold) {
			continue
		}
		if needsLyric && (alt.Lyrics != "" || alt.Source == NetEase) {
			attempts++
			other := c.Resolve(ctx, alt, OnlyLyrics)
			v := other.Candidate
			if strings.TrimSpace(v.Lyrics) != "" {
				if scope == OnlyLyrics {
					return other
				}
				d.Candidate.Lyrics, d.Candidate.Translation, d.Candidate.Romanization, d.Candidate.WordLyrics = v.Lyrics, v.Translation, v.Romanization, v.WordLyrics
				d.LyricsFrom = v.Source
				needsLyric = false
			}
		}
		if needsCover && (alt.ArtURL != "" || alt.Source == NetEase) {
			attempts++
			other := c.Resolve(ctx, alt, OnlyCover)
			if len(other.Cover) > 0 {
				if scope == OnlyCover {
					return other
				}
				d.Cover = other.Cover
				d.CoverFrom = alt.Source
				needsCover = false
			}
		}
	}
	return d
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
