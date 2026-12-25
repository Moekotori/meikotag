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
	discID string
	// Direct ID lookups already contain the complete track list. Keep that
	// immutable response only with its search result, never in a shared cache.
	brainz                                           *mbRelease
	discogs                                          *discogsRelease
	Label, Catalog, Barcode, Medium, Note            string
	Source, ID, Title, Artist, Country, Date, ArtURL string
	Count                                            int
}
type appleRecord struct {
	Kind, WrapperType                                                                                         string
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
	q, e := parseLookup(source, term)
	if e != nil {
		return nil, e
	}
	switch q.source {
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
		return c.brainzAlbums(context.WithValue(ctx, albumRequest{}, true), q)
	case Discogs:
		return c.discogsAlbums(ctx, q)
	default:
		return nil, errors.New("未知专辑来源")
	}
	return out, nil
}

type albumRequest struct{}

func (c *Client) AlbumCover(ctx context.Context, a Album) ([]byte, error) {
	ctx = context.WithValue(ctx, albumRequest{}, true)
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
		declared := a.Count
		seen := make(map[int64]bool)
		for _, v := range data.Results {
			if v.CollectionID == id && v.TrackCount > 0 && (v.TrackID == 0 || v.DiscCount <= 1) {
				declared = max(declared, v.TrackCount)
			}
			if seen[v.TrackID] {
				continue
			}
			if v.Kind != "" && v.Kind != "song" || v.WrapperType != "" && v.WrapperType != "track" || v.TrackName == "" || v.CollectionID != id || v.TrackID <= 0 {
				continue
			}
			seen[v.TrackID] = true
			item := newCandidate(ITunes, strconv.FormatInt(v.TrackID, 10), v.TrackName, v.ArtistName, a.Title, v.TrackTimeMillis)
			set(item.Tags, "GENRE", v.PrimaryGenreName)
			total := v.TrackCount
			if v.DiscCount > 1 {
				total = 0
			}
			add(item, v.TrackNumber, v.DiscNumber, total, v.DiscCount)
		}
		if declared > 0 && len(tracks) != declared {
			return nil, fmt.Errorf("iTunes 曲目表不完整，取得 %d 首，声明 %d 首。请换用其他发行来源", len(tracks), declared)
		}
		if declared == 0 && len(tracks) >= 200 {
			return nil, fmt.Errorf("iTunes 已取得 %d 首，达到查询上限，无法确认整专曲数", len(tracks))
		}
	case MusicBrainz, Discogs:
		var err error
		if a.Source == MusicBrainz {
			tracks, err = c.releaseTracks(context.WithValue(ctx, albumRequest{}, true), a)
		} else {
			tracks, err = c.discogsTracks(ctx, a)
		}
		if err != nil {
			return nil, err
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
