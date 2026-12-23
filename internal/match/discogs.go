package match

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type discogsKey struct{}

func WithDiscogsToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, discogsKey{}, strings.TrimSpace(token))
}

func (c *Client) discogs(ctx context.Context, path string, out any) error {
	token, _ := ctx.Value(discogsKey{}).(string)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("MEIKOTAG_DISCOGS_TOKEN"))
	}
	if token == "" {
		return errors.New("请填写 Discogs 个人令牌后查询发行资料")
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "https://api.discogs.com"+path, nil)
	if e != nil || len(token) > 512 || strings.ContainsAny(token, "\r\n") {
		return errors.New("请检查 Discogs 查询条件和令牌")
	}
	req.Header.Set("Authorization", "Discogs token="+token)
	return c.privateJSON(ctx, req, out)
}

type discogsArtist struct{ Name, Anv, Join, Role string }

func discogsByline(artists []discogsArtist) string {
	var b strings.Builder
	for i, v := range artists {
		if i > 0 {
			sep := artists[i-1].Join
			if sep == "" || sep == "," {
				b.WriteString(", ")
			} else {
				b.WriteString(" " + sep + " ")
			}
		}
		b.WriteString(cmp.Or(v.Anv, v.Name))
	}
	return b.String()
}

type discogsTrack struct {
	Title, Position, Duration string
	Type                      string `json:"type_"`
	Artists, Extraartists     []discogsArtist
	Sub                       []discogsTrack `json:"sub_tracks"`
}
type discogsRelease struct {
	ID                              int64
	Title, Country, Released, Thumb string
	Year                            int
	Artists                         []discogsArtist
	Tracklist                       []discogsTrack
	Genres, Styles                  []string
	Labels                          []struct{ Name, Catno string }
	Formats                         []struct{ Name string }
	Identifiers                     []struct{ Type, Value string }
	Images                          []struct{ Type, URI string }
}

func discogsImage(s string) string {
	u, e := url.Parse(s)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Host != "i.discogs.com" && u.Host != "i.discogsusercontent.com" {
		return ""
	}
	return s
}

func (r discogsRelease) album() Album {
	a := Album{Source: Discogs, ID: strconv.FormatInt(r.ID, 10), Title: r.Title, Country: r.Country, Artist: discogsByline(r.Artists), Date: r.Released, ArtURL: discogsImage(r.Thumb)}
	if a.Date == "" && r.Year > 0 {
		a.Date = strconv.Itoa(r.Year)
	}
	for _, i := range r.Images {
		if path := discogsImage(i.URI); path != "" && (a.ArtURL == "" || i.Type == "primary") {
			a.ArtURL = path
			if i.Type == "primary" {
				break
			}
		}
	}
	for _, id := range r.Identifiers {
		if id.Type == "Barcode" {
			a.Barcode = strings.ReplaceAll(id.Value, " ", "")
			break
		}
	}
	if len(r.Labels) > 0 {
		a.Label, a.Catalog = r.Labels[0].Name, r.Labels[0].Catno
	}
	if len(r.Formats) > 0 {
		a.Medium = r.Formats[0].Name
	}
	for range r.rows() {
		a.Count++
	}
	return a
}

func (c *Client) discogsDetail(ctx context.Context, id string) (discogsRelease, error) {
	var r discogsRelease
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return r, errors.New("无效的 Discogs 发行编号")
	}
	if e := c.discogs(ctx, "/releases/"+strconv.FormatInt(n, 10), &r); e != nil {
		return r, e
	}
	if r.ID != n || r.Title == "" {
		return r, errors.New("Discogs 发行编号或标题不符")
	}
	return r, nil
}

func (c *Client) discogsForAlbum(ctx context.Context, a Album) (discogsRelease, error) {
	if err := ctx.Err(); err != nil {
		return discogsRelease{}, err
	}
	if a.discogs != nil && strconv.FormatInt(a.discogs.ID, 10) == a.ID {
		return *a.discogs, nil
	}
	return c.discogsDetail(ctx, a.ID)
}
func (c *Client) discogsAlbums(ctx context.Context, q albumLookup) ([]Album, error) {
	if q.key == "id" {
		r, e := c.discogsDetail(ctx, q.text)
		if e != nil {
			return nil, e
		}
		a := r.album()
		a.discogs = &r
		return []Album{a}, nil
	}
	params := map[string]string{"type": "release", "per_page": "35", cmp.Or(q.key, "q"): q.text}
	var data struct {
		Results []struct {
			ID                          int64
			Title, Country, Year, Catno string
			Cover                       string `json:"cover_image"`
			Label, Format, Barcode      []string
		}
	}
	if e := c.discogs(ctx, queryURL("/database/search", params), &data); e != nil {
		return nil, e
	}
	var out []Album
	for _, v := range data.Results {
		if v.ID <= 0 || v.Title == "" {
			continue
		}
		a := Album{Source: Discogs, ID: strconv.FormatInt(v.ID, 10), Title: v.Title, Country: v.Country, Date: v.Year, Catalog: v.Catno, ArtURL: discogsImage(v.Cover), Label: strings.Join(v.Label, " / "), Medium: strings.Join(v.Format, " / ")}
		if artist, title, ok := strings.Cut(v.Title, " - "); ok {
			a.Title, a.Artist = title, artist
		}
		if len(v.Barcode) > 0 {
			a.Barcode = v.Barcode[0]
		}
		out = append(out, a)
	}
	return out, nil
}
