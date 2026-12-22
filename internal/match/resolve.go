package match

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	var data struct {
		Songs []struct {
			No    int
			Disc  string
			Album struct {
				PicURL, Company string
				Artist          struct{ Name string }
			}
		}
	}
	path := queryURL("https://music.163.com/api/song/detail/", map[string]string{"id": cand.ID, "ids": "[" + cand.ID + "]"})
	if e := c.json(ctx, path, &data); e != nil {
		return e
	}
	if len(data.Songs) == 0 {
		return errors.New("没有专辑信息")
	}
	song := data.Songs[0]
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
	WordSource string
	Candidate  Candidate
	Cover      []byte
	Problems   []string
}

// Resolve only the scope that the user requested. No artwork is downloaded
// by a lyrics search, and catalog lookups never send a local path or audio.
func (c *Client) Resolve(ctx context.Context, cand Candidate, scope string) Resolved {
	cand.Tags = cand.Tags.Copy()
	r := Resolved{}
	if cand.Source == QQ && (scope == OnlyLyrics || scope == All) {
		if e := c.qqLyrics(ctx, &cand); e != nil {
			r.Problems = append(r.Problems, e.Error())
		}
	}
	if cand.Source == NetEase {
		if scope != OnlyLyrics {
			if e := c.detail(ctx, &cand); e != nil {
				r.Problems = append(r.Problems, e.Error())
			}
		}
		if scope == OnlyLyrics || scope == All {
			if e := c.lyric(ctx, &cand); e != nil {
				r.Problems = append(r.Problems, e.Error())
			}
		}
	}
	if scope == OnlyCover || scope == All || scope == TagsAndCover {
		if cand.ArtURL != "" {
			b, e := c.get(ctx, cand.ArtURL, media.MaxCover)
			if e == nil {
				_, e = media.CheckCover(b)
			}
			if e != nil {
				r.Problems = append(r.Problems, "封面 · "+e.Error())
			} else {
				r.Cover = b
			}
		} else if scope == OnlyCover {
			r.Problems = append(r.Problems, "此来源没有封面")
		}
	}
	if scope == OnlyLyrics && cand.Lyrics == "" && len(r.Problems) == 0 {
		r.Problems = append(r.Problems, "此版本没有可用歌词")
	}
	r.Candidate = cand
	return r
}

// Values never mixes an unconfirmed recording from another result into
// this one. The user can pick the exact fields from this patch.
func (r Resolved) Values(scope string, existing media.Tags, hasCover, emptyOnly bool) media.Patch {
	p := media.Patch{Tags: media.Tags{}}
	add := func(k string, v []string) {
		if len(v) == 0 || strings.TrimSpace(v[0]) == "" || existing.ConflictingID(k) || emptyOnly && len(existing[k]) > 0 {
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
	if p.ChangeCover && bytes.Equal(local.Cover, p.Cover) {
		p.ChangeCover = false
		p.Cover = nil
	}
	return p
}
