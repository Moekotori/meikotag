package match

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// ArtChoice is metadata only. Do not fetch a whole booklet for a single cover.
type ArtChoice struct {
	Source, Name string
	Kind         byte
	album        Album
}

func (a ArtChoice) Album() Album { return a.album }

func archiveImageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" || u.Scheme != "http" && u.Scheme != "https" || u.Host != "coverartarchive.org" && u.Host != "archive.org" && !strings.HasSuffix(u.Host, ".archive.org") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

func artType(front, back bool, types []string) byte {
	if front {
		return 3
	}
	if back {
		return 4
	}
	for _, t := range types {
		switch strings.ToLower(t) {
		case "front":
			return 3
		case "back":
			return 4
		case "booklet", "liner":
			return 5
		case "medium", "disc":
			return 6
		case "artist":
			return 8
		case "illustration":
			return 18
		}
	}
	return 0
}

func (c *Client) ReleaseArt(ctx context.Context, a Album) ([]ArtChoice, error) {
	ctx = context.WithValue(ctx, albumRequest{}, true)
	var out []ArtChoice
	seen := map[string]bool{}
	add := func(source, name, path string, kind byte) {
		if path == "" || seen[path] || len(out) >= 512 {
			return
		}
		seen[path] = true
		v := a
		v.ArtURL = path
		out = append(out, ArtChoice{Source: source, Name: name, Kind: kind, album: v})
	}
	switch a.Source {
	case MusicBrainz:
		if !releaseID.MatchString(a.ID) {
			return nil, errors.New("无效的发行编号")
		}
		var data struct {
			Images []struct {
				Image, Comment string
				Types          []string
				Front, Back    bool
				Thumbnails     map[string]string
			}
		}
		if err := c.json(ctx, "https://coverartarchive.org/release/"+a.ID, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Images {
			name := strings.TrimSpace(strings.Join(v.Types, " / ") + " " + v.Comment)
			kind := artType(v.Front, v.Back, v.Types)
			add("Cover Art Archive", name, archiveImageURL(v.Image), kind)
			if url := archiveImageURL(v.Thumbnails["1200"]); url != "" {
				add("Cover Art Archive", "1200 px · "+name, url, kind)
			}
		}
	case Discogs:
		r, err := c.discogsForAlbum(ctx, a)
		if err != nil {
			return nil, err
		}
		for _, v := range r.Images {
			var kind byte
			if v.Type == "primary" {
				kind = 3
			}
			add(Discogs, v.Type, discogsImage(v.URI), kind)
		}
	case ITunes:
		add(ITunes, a.Title, a.ArtURL, 3)
	default:
		return nil, errors.New("未知的图片来源")
	}
	if len(out) == 0 {
		return nil, errors.New("该发行版本没有可用图片")
	}
	return out, nil
}
