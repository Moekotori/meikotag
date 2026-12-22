package match

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"meikotag/internal/lazyregexp"
	"meikotag/internal/media"
)

type Album struct {
	Source, ID, Title, Artist, Country, Date, ArtURL string
	Count                                            int
}
type appleRecord struct {
	CollectionID, TrackID, TrackTimeMillis                                                                    int64
	TrackCount, DiscCount, TrackNumber, DiscNumber                                                            int
	CollectionName, ArtistName, TrackName, CollectionArtistName, ArtworkURL100, ReleaseDate, PrimaryGenreName string
}

var releaseID = lazyregexp.New(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (c *Client) Albums(ctx context.Context, source, term, country string) ([]Album, error) {
	term = strings.TrimSpace(term)
	if term == "" || len(term) > 512 {
		return nil, errors.New("请输入有效的专辑名或艺术家")
	}
	var out []Album
	switch source {
	case ITunes:
		var data struct{ Results []appleRecord }
		path := queryURL("https://itunes.apple.com/search", map[string]string{"term": term, "entity": "album", "media": "music", "limit": "35", "country": country})
		if err := c.json(ctx, path, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Results {
			if v.CollectionID <= 0 || v.CollectionName == "" {
				continue
			}
			out = append(out, Album{Source: source, ID: strconv.FormatInt(v.CollectionID, 10), Title: v.CollectionName, Artist: v.ArtistName, Country: country, Date: strings.Split(v.ReleaseDate, "T")[0], ArtURL: v.ArtworkURL100, Count: v.TrackCount})
		}
	case MusicBrainz:
		var data struct {
			Releases []struct {
				ID, Title, Country, Date string
				Credit                   []credit `json:"artist-credit"`
				Count                    int      `json:"track-count"`
			}
		}
		path := queryURL("https://musicbrainz.org/ws/2/release/", map[string]string{"query": strconv.Quote(term), "fmt": "json", "limit": "35"})
		if err := c.json(ctx, path, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Releases {
			if !releaseID.MatchString(v.ID) || v.Title == "" {
				continue
			}
			out = append(out, Album{Source: source, ID: v.ID, Title: v.Title, Artist: credited(v.Credit), Country: v.Country, Date: v.Date, Count: v.Count, ArtURL: "https://coverartarchive.org/release/" + v.ID + "/front-1200"})
		}
	default:
		return nil, errors.New("未知专辑来源")
	}
	return out, nil
}
func (c *Client) AlbumCover(ctx context.Context, a Album) ([]byte, error) {
	if a.ArtURL == "" {
		return nil, errors.New("此版本没有封面")
	}
	path := a.ArtURL
	if a.Source == ITunes {
		path = strings.Replace(path, "100x100bb", "1200x1200bb", 1)
	}
	b, err := c.get(ctx, path, media.MaxCover)
	if err != nil && path != a.ArtURL && ctx.Err() == nil && !strings.Contains(err.Error(), "429") {
		b, err = c.get(ctx, a.ArtURL, media.MaxCover)
	}
	if err == nil {
		_, err = media.CheckCover(b)
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}
func (c *Client) AlbumTracks(ctx context.Context, a Album) ([]Candidate, error) {
	var tracks []Candidate
	add := func(v Candidate, pos, disc, total, discs int) {
		set(v.Tags, "ALBUMARTIST", a.Artist)
		set(v.Tags, "DATE", a.Date)
		numeric(v.Tags, "TRACKNUMBER", pos)
		numeric(v.Tags, "DISCNUMBER", disc)
		numeric(v.Tags, "TRACKTOTAL", total)
		numeric(v.Tags, "DISCTOTAL", discs)
		tracks = append(tracks, v)
	}
	switch a.Source {
	case ITunes:
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("无效的专辑编号")
		}
		var data struct{ Results []appleRecord }
		path := queryURL("https://itunes.apple.com/lookup", map[string]string{"id": a.ID, "entity": "song", "limit": "200", "country": a.Country})
		if err = c.json(ctx, path, &data); err != nil {
			return nil, err
		}
		slices.SortStableFunc(data.Results, func(x, y appleRecord) int {
			if x.DiscNumber != y.DiscNumber {
				return cmp.Compare(x.DiscNumber, y.DiscNumber)
			}
			return cmp.Compare(x.TrackNumber, y.TrackNumber)
		})
		for _, v := range data.Results {
			if v.TrackName == "" || v.CollectionID != id || v.TrackID <= 0 {
				continue
			}
			item := newCandidate(ITunes, strconv.FormatInt(v.TrackID, 10), v.TrackName, v.ArtistName, a.Title, v.TrackTimeMillis)
			set(item.Tags, "GENRE", v.PrimaryGenreName)
			total := v.TrackCount
			if v.DiscCount > 1 {
				total = 0
			}
			add(item, v.TrackNumber, v.DiscNumber, total, v.DiscCount)
		}
	case MusicBrainz:
		if !releaseID.MatchString(a.ID) {
			return nil, errors.New("无效的发行编号")
		}
		var data struct {
			Media []struct {
				Position int
				Tracks   []struct {
					Title     string
					Length    int64
					Position  int
					Credit    []credit `json:"artist-credit"`
					Recording struct {
						ID, Title string
						Length    int64
						Credit    []credit `json:"artist-credit"`
					}
				}
			}
		}
		path := queryURL("https://musicbrainz.org/ws/2/release/"+a.ID, map[string]string{"inc": "recordings artist-credits", "fmt": "json"})
		if err := c.json(ctx, path, &data); err != nil {
			return nil, err
		}
		for _, disc := range data.Media {
			for _, v := range disc.Tracks {
				if v.Title == "" {
					v.Title = v.Recording.Title
				}
				if v.Title == "" {
					continue
				}
				if len(v.Credit) == 0 {
					v.Credit = v.Recording.Credit
				}
				item := newCandidate(MusicBrainz, v.Recording.ID, v.Title, credited(v.Credit), a.Title, cmp.Or(v.Length, v.Recording.Length))
				set(item.Tags, "MUSICBRAINZ_ALBUMID", a.ID)
				set(item.Tags, "MUSICBRAINZ_TRACKID", v.Recording.ID)
				set(item.Tags, "RELEASECOUNTRY", a.Country)
				add(item, v.Position, disc.Position, len(disc.Tracks), len(data.Media))
			}
		}
	default:
		return nil, errors.New("未知专辑来源")
	}
	if len(tracks) == 0 {
		return nil, errors.New("来源没有返回可用曲目")
	}
	if len(tracks) > 2000 {
		return nil, fmt.Errorf("此发行版本包含 %d 首，请选用较小的版本", len(tracks))
	}
	return tracks, nil
}
