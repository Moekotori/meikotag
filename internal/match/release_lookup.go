package match

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

const Discogs = "Discogs"

type albumLookup struct{ source, key, text string }

// AlbumProvider lets the dialog reveal the correct credential field before
// looking up links pasted while another provider was selected.
func AlbumProvider(source, term string) string {
	q, err := parseLookup(source, term)
	if err != nil {
		return source
	}
	return q.source
}

// A pasted URL is an identifier, never a URL to request. Build every HTTP
// address on the provider host and distinguish release groups from releases.
func parseLookup(source, text string) (albumLookup, error) {
	q := albumLookup{source: source, text: strings.TrimSpace(text)}
	bad := errors.New("请输入有效的发行版本链接、编号或专辑关键词")
	if q.text == "" || len(q.text) > 512 || strings.ContainsAny(q.text, "\r\n\x00") {
		return q, bad
	}
	if strings.Contains(q.text, "://") {
		u, e := url.Parse(q.text)
		if e != nil || u.User != nil || u.Port() != "" || u.Scheme != "https" && u.Scheme != "http" {
			return q, bad
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		switch strings.ToLower(u.Hostname()) {
		case "musicbrainz.org", "www.musicbrainz.org":
			if len(parts) != 2 || parts[0] != "release" || !releaseID.MatchString(parts[1]) {
				return q, bad
			}
			q = albumLookup{MusicBrainz, "id", parts[1]}
		case "discogs.com", "www.discogs.com", "api.discogs.com":
			if len(parts) == 3 && len(parts[0]) == 2 {
				parts = parts[1:]
			}
			if len(parts) != 2 || parts[0] != "release" && parts[0] != "releases" {
				return q, bad
			}
			id, _, _ := strings.Cut(parts[1], "-")
			q = albumLookup{Discogs, "id", id}
		default:
			return q, bad
		}
	} else if releaseID.MatchString(q.text) {
		q.source, q.key = MusicBrainz, "id"
	} else if pre, v, ok := strings.Cut(q.text, ":"); ok {
		switch strings.ToLower(strings.TrimSpace(pre)) {
		case "barcode", "条码", "条形码":
			q.key = "barcode"
		case "catno", "目录号", "目录编号":
			q.key = "catno"
		case "release", "发行", "id":
			q.key = "id"
		case "discogs":
			q.source, q.key = Discogs, "id"
		}
		if q.key != "" {
			q.text = strings.TrimSpace(v)
			if q.source == ITunes {
				q.source = MusicBrainz
			}
		}
	} else if source == Discogs {
		if _, err := strconv.ParseUint(q.text, 10, 63); err == nil {
			q.key = "id"
		}
	}
	if q.text == "" {
		return q, bad
	}
	if q.key == "id" {
		switch q.source {
		case MusicBrainz:
			if !releaseID.MatchString(q.text) {
				return q, bad
			}
			q.text = strings.ToLower(q.text)
		case Discogs:
			id, err := strconv.ParseUint(q.text, 10, 63)
			if err != nil || id == 0 {
				return q, bad
			}
			q.text = strconv.FormatUint(id, 10)
		default:
			return q, bad
		}
	}
	if q.key == "barcode" {
		q.text = strings.NewReplacer(" ", "", "-", "").Replace(q.text)
		if _, e := strconv.ParseUint(q.text, 10, 64); e != nil || len(q.text) < 6 || len(q.text) > 18 {
			return q, errors.New("请检查条码数字")
		}
	}
	return q, nil
}

func (c *Client) brainzAlbums(ctx context.Context, q albumLookup) ([]Album, error) {
	if q.key == "id" {
		r, e := c.readRelease(ctx, q.text)
		if e != nil {
			return nil, e
		}
		if r.Title == "" {
			return nil, errors.New("发行资料不完整")
		}
		a := r.album()
		a.brainz = &r
		return []Album{a}, nil
	}
	query := strconv.Quote(q.text)
	if q.key != "" {
		query = q.key + ":" + query
	}
	var data struct{ Releases []mbRelease }
	path := queryURL("https://musicbrainz.org/ws/2/release/", map[string]string{"query": query, "fmt": "json", "limit": "35"})
	if e := c.json(ctx, path, &data); e != nil {
		return nil, e
	}
	var out []Album
	for _, r := range data.Releases {
		if !releaseID.MatchString(r.ID) || r.Title == "" {
			continue
		}
		out = append(out, r.album())
	}
	return out, nil
}
