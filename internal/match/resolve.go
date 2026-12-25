package match

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"meikotag/internal/media"
)

func (c *Client) netease(ctx context.Context, q Query) ([]Candidate, error) {
	var data struct {
		Code   int
		Result struct {
			Songs []struct {
				ID, Duration int64
				Name         string
				Artists      []struct{ Name string }
				Album        struct {
					Name        string
					PublishTime int64
					Artist      struct{ Name string }
				}
			}
		}
	}
	path := queryURL("https://music.163.com/api/search/get/web", map[string]string{"s": strings.TrimSpace(q.Title + " " + q.Artist), "type": "1", "offset": "0", "limit": "12"})
	if e := c.json(ctx, path, &data); e != nil {
		return nil, e
	}
	if data.Code != 200 {
		return nil, fmt.Errorf("服务状态 %d", data.Code)
	}
	var out []Candidate
	for _, s := range data.Result.Songs {
		var artists []string
		for _, a := range s.Artists {
			if name := strings.TrimSpace(a.Name); name != "" {
				artists = append(artists, name)
			}
		}
		item := newCandidate(NetEase, strconv.FormatInt(s.ID, 10), s.Name, strings.Join(artists, " / "), s.Album.Name, s.Duration)
		if len(artists) > 1 {
			item.Tags["ARTIST"] = artists
		}
		set(item.Tags, "ALBUMARTIST", s.Album.Artist.Name)
		if s.Album.PublishTime > 0 {
			set(item.Tags, "DATE", time.UnixMilli(s.Album.PublishTime).UTC().Format("2006-01-02"))
		}
		out = append(out, item)
	}
	return out, nil
}
func (c *Client) detail(ctx context.Context, cand *Candidate) error {
	song, e := c.songDetail(ctx, cand.ID)
	if e != nil {
		return e
	}
	cand.ArtURL = strings.Replace(song.Album.PicURL, "http://", "https://", 1)
	set(cand.Tags, "ALBUMARTIST", song.Album.Artist.Name)
	set(cand.Tags, "LABEL", song.Album.Company)
	numeric(cand.Tags, "TRACKNUMBER", song.No)
	set(cand.Tags, "DISCNUMBER", song.Disc)
	return nil
}
func (c *Client) lyric(ctx context.Context, cand *Candidate) error {
	type track struct{ Lyric string }
	var data struct {
		Lrc, Tlyric, Romalrc, Yrc track
		Nolyric, Uncollected      bool
		Code                      int
	}
	path := queryURL("https://music.163.com/api/song/lyric", map[string]string{"id": cand.ID, "lv": "-1", "kv": "-1", "tv": "-1", "rv": "-1", "yv": "-1"})
	if e := c.json(ctx, path, &data); e != nil {
		return e
	}
	if data.Code != 200 || data.Nolyric || data.Uncollected {
		return errors.New("未收录歌词或纯音乐")
	}
	cand.Lyrics = data.Lrc.Lyric
	cand.Translation = data.Tlyric.Lyric
	cand.Romanization = data.Romalrc.Lyric
	cand.WordLyrics = data.Yrc.Lyric
	return nil
}

type Resolved struct {
	ambiguousFallback                         bool
	WordSource                                string
	Candidate                                 Candidate
	Cover                                     []byte
	Problems                                  []string
	LyricsFrom, CoverFrom                     string
	detailProblem, lyricProblem, coverProblem string
}

// Resolve only the scope that the user requested. No artwork is downloaded
// by a lyrics search, and catalog lookups never send a local path or audio.
func (c *Client) Resolve(ctx context.Context, cand Candidate, scope string) Resolved {
	return c.ResolveWith(ctx, cand, scope, Options{})
}

func (c *Client) ResolveWith(ctx context.Context, x Candidate, scope string, opt Options) Resolved {
	return c.resolveOptions(ctx, x, scope, opt, false)
}
func (c *Client) resolve(ctx context.Context, x Candidate, scope string, haveLyrics, haveCover bool) Resolved {
	return c.resolveOptions(ctx, x, scope, Options{SkipCover: haveCover}, haveLyrics)
}
func (c *Client) resolveOptions(ctx context.Context, x Candidate, scope string, opt Options, haveLyrics bool) Resolved {
	cand := x
	cand.Tags = x.Tags.Copy()
	wantLyrics := !haveLyrics && (scope == OnlyLyrics || scope == All)
	wantCover := !opt.SkipCover && (scope == OnlyCover || scope == All || scope == TagsAndCover)
	wantDetail := x.Source == NetEase && scope != OnlyLyrics
	wantAMLL := opt.AMLL && wantLyrics && (x.Source == NetEase || x.Source == QQ || x.Source == ITunes)

	// Independent requests use separate results. The metadata lookup owns
	// the tag map and determines the final artwork URL for NetEase.
	var wg sync.WaitGroup
	var word string
	var wordErr, lyricsErr error
	if wantAMLL {
		wg.Go(func() { word, wordErr = c.FetchAMLL(ctx, x) })
	}
	words := x
	if wantLyrics && (x.Source == NetEase || x.Source == QQ) {
		load := func() {
			if x.Source == NetEase {
				lyricsErr = c.lyric(ctx, &words)
			} else {
				lyricsErr = c.qqLyrics(ctx, &words)
			}
		}
		if wantDetail || wantCover && cand.ArtURL != "" {
			wg.Go(load)
		} else {
			load()
		}
	}
	var r Resolved
	if wantDetail {
		if err := c.detail(ctx, &cand); err != nil {
			r.detailProblem = "标签详情 · " + err.Error()
			r.Problems = append(r.Problems, r.detailProblem)
		}
	}
	var coverErr error
	if wantCover && cand.ArtURL != "" {
		r.Cover, coverErr = c.fetchArt(ctx, cand.ArtURL)
	}
	wg.Wait()
	cand.Lyrics, cand.Translation = words.Lyrics, words.Translation
	cand.Romanization, cand.WordLyrics = words.Romanization, words.WordLyrics
	if lyricsErr != nil {
		r.lyricProblem = "歌词 · " + lyricsErr.Error()
		r.Problems = append(r.Problems, r.lyricProblem)
	}
	if coverErr != nil {
		r.coverProblem = "封面 · " + coverErr.Error()
		r.Problems = append(r.Problems, r.coverProblem)
	} else if wantCover && scope == OnlyCover && cand.ArtURL == "" {
		r.Problems = append(r.Problems, "此来源没有封面")
	}
	if wantAMLL && wordErr == nil {
		cand.WordLyrics = word
		r.WordSource = AMLL
	} else {
		if scope == OnlyLyrics && cand.Lyrics == "" && len(r.Problems) == 0 {
			r.Problems = append(r.Problems, "此版本没有可用歌词")
		}
		if wordErr != nil && ctx.Err() == nil {
			r.Problems = append(r.Problems, "AMLL · "+wordErr.Error())
		}
	}
	r.Candidate = cand
	return r
}

// Values never mixes an unconfirmed recording from another result into
// this one. The user can pick the exact fields from this patch.
func (r Resolved) Values(scope string, existing media.Tags, hasCover, emptyOnly bool) media.Patch {
	p := media.Patch{Tags: media.Tags{}}
	if emptyOnly && EditionOf(existing).Conflict(r.Candidate.Edition(), scope == OnlyLyrics) != "" {
		return p
	}
	add := func(k string, v []string) {
		if len(v) == 0 || strings.TrimSpace(v[0]) == "" || existing.ConflictingValue(k) || emptyOnly && len(existing[k]) > 0 {
			return
		}
		if k == "TRACKTOTAL" || k == "DISCTOTAL" {
			numberKey := strings.TrimSuffix(k, "TOTAL") + "NUMBER"
			if _, total, combined := strings.Cut(existing.First(numberKey), "/"); combined && total != "" && len(existing[k]) == 0 {
				// Keep a combined ID3-style number as one editable field.
				return
			}
		}
		if (k == "TRACKNUMBER" || k == "DISCNUMBER") && !strings.Contains(v[0], "/") {
			before, total, combined := strings.Cut(existing.First(k), "/")
			if combined && total != "" {
				want := r.Candidate.Tags.First(strings.TrimSuffix(k, "NUMBER") + "TOTAL")
				n, err := strconv.Atoi(v[0])
				old, oldErr := strconv.Atoi(before)
				if err == nil && oldErr == nil && old == n && (want == "" || want == total) {
					return
				}
				if want != "" {
					total = want
				}
				v = []string{v[0] + "/" + total}
			}
		}
		if media.IsLyrics(k) && len(v) == 1 {
			v = media.KeepOtherLyrics(existing[k], v[0])
		}
		if !slices.Equal(v, existing[k]) {
			p.Tags[k] = v
		}
	}
	if scope == OnlyTags || scope == All || scope == TagsAndCover {
		for k, v := range r.Candidate.Tags {
			if media.IsLyrics(k) && scope != All {
				continue
			}
			add(k, v)
		}
	}
	if scope == OnlyLyrics || scope == All {
		add("LYRICS", []string{r.Candidate.Lyrics})
		add("LYRICS:TRANSLATION", []string{r.Candidate.Translation})
		add("LYRICS:ROMANIZATION", []string{r.Candidate.Romanization})
		add("LYRICS:WORD", []string{r.Candidate.WordLyrics})
	}
	if (scope == OnlyCover || scope == All || scope == TagsAndCover) && len(r.Cover) > 0 && (!emptyOnly || !hasCover) {
		p.ChangeCover = true
		p.Cover = r.Cover
	}
	return p
}

// ForTrack is shared by the preview, automatic fill and batch writes.
func (r Resolved) ForTrack(scope string, local media.Record, emptyOnly bool) media.Patch {
	p := r.Values(scope, local.Tags, local.HasCover, emptyOnly)
	if p.ChangeCover && (local.SameCover(p.Cover) || local.CoverDowngrade(p.Cover)) {
		p.ChangeCover = false
		p.Cover = nil
	}
	return p
}

type artKey struct{}
type artPermit struct {
	pool chan struct{}
	held bool
}

// Keep at most two potentially large images resident through the file
// write. Waiting for a lyric or a detail response uses no image slot.
func WithArtLimit(ctx context.Context, pool chan struct{}) (context.Context, func()) {
	p := &artPermit{pool: pool}
	return context.WithValue(ctx, artKey{}, p), func() {
		if p.held {
			<-p.pool
		}
	}
}
func (c *Client) fetchArt(ctx context.Context, path string) ([]byte, error) {
	if p, ok := ctx.Value(artKey{}).(*artPermit); ok && !p.held {
		select {
		case p.pool <- struct{}{}:
			p.held = true
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return c.cover(ctx, path)
}
