package match

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"meikotag/internal/media"
)

// ArtistPortrait never uses a release image or the first fuzzy search result.
// An empty result means the name is ambiguous or has no usable portrait.
func (c *Client) ArtistPortrait(ctx context.Context, name string) ([]byte, error) {
	name = strings.TrimSpace(name)
	switch strings.ToLower(name) {
	case "", "unknown", "unknown artist", "various", "various artists", "va", "v.a.", "群星", "未知", "未知艺术家", "未知艺人", "佚名":
		return nil, nil
	}
	if len(name) > 512 {
		return nil, nil
	}
	c.mu.Lock()
	cooling := time.Now().Before(c.portraitRetry)
	c.mu.Unlock()
	if cooling {
		return c.deezerPortrait(ctx, name)
	}
	b, err := c.neteasePortrait(ctx, name)
	// Only switch on a blocked request. An ambiguous identity stays empty.
	if errors.Is(err, responseStatus(405)) || errors.Is(err, responseStatus(406)) || errors.Is(err, responseStatus(429)) || errors.Is(err, responseStatus(503)) {
		c.mu.Lock()
		c.portraitRetry = time.Now().Add(5 * time.Minute)
		c.mu.Unlock()
		return c.deezerPortrait(ctx, name)
	}
	return b, err
}

func (c *Client) neteasePortrait(ctx context.Context, name string) ([]byte, error) {
	type artist struct {
		ID                int64
		Name, Img1v1URL   string
		Alias, TransNames []string
	}
	var data struct {
		Code   int
		Result struct{ Artists []artist }
	}
	path := queryURL("https://music.163.com/api/search/get/web", map[string]string{"s": name, "type": "100", "offset": "0", "limit": "20"})
	if err := c.json(ctx, path, &data); err != nil {
		return nil, err
	}
	if data.Code != 200 {
		if data.Code == 405 || data.Code == 406 || data.Code == 429 || data.Code == 503 {
			return nil, responseStatus(data.Code)
		}
		return nil, fmt.Errorf("网易云音乐服务状态 %d", data.Code)
	}
	var hit artist
	for _, v := range data.Result.Artists {
		if v.ID <= 0 {
			continue
		}
		equal := func(value string) bool { return strings.EqualFold(strings.TrimSpace(value), name) }
		if !equal(v.Name) && !slices.ContainsFunc(v.Alias, equal) && !slices.ContainsFunc(v.TransNames, equal) {
			continue
		}
		if hit.ID != 0 && hit.ID != v.ID {
			return nil, nil
		}
		hit = v
	}
	u, err := url.Parse(hit.Img1v1URL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.HasSuffix(u.Host, ".music.126.net") || u.Path == "" || strings.HasSuffix(u.Path, "/5639395138885805.jpg") {
		return nil, nil
	}
	u.Scheme, u.RawQuery, u.Fragment = "https", "param=560y560", ""
	return c.downloadPortrait(ctx, u.String())
}

func (c *Client) deezerPortrait(ctx context.Context, name string) ([]byte, error) {
	type artist struct {
		ID     int64
		Name   string
		Image  string `json:"picture_big"`
		Albums int    `json:"nb_album"`
	}
	var data struct {
		Data  []artist
		Error *struct{ Code int }
	}
	path := queryURL("https://api.deezer.com/search/artist", map[string]string{"q": name, "limit": "20"})
	if err := c.json(ctx, path, &data); err != nil {
		return nil, err
	}
	if data.Error != nil {
		if data.Error.Code == 4 {
			c.mu.Lock()
			c.last["api.deezer.com"] = time.Now().Add(15 * time.Second)
			c.mu.Unlock()
		}
		return nil, fmt.Errorf("Deezer 服务状态 %d", data.Error.Code)
	}
	var hit artist
	for _, v := range data.Data {
		if v.ID <= 0 || !strings.EqualFold(strings.TrimSpace(v.Name), name) {
			continue
		}
		if hit.ID != 0 && hit.ID != v.ID {
			return nil, nil
		}
		hit = v
	}
	if hit.Albums <= 0 || !strings.HasPrefix(hit.Image, "https://cdn-images.dzcdn.net/images/artist/") || strings.Contains(hit.Image, "/00000000000000000000000000000000/") {
		return nil, nil
	}
	return c.downloadPortrait(ctx, hit.Image)
}

func (c *Client) downloadPortrait(ctx context.Context, path string) ([]byte, error) {
	b, err := c.get(ctx, path, 4<<20)
	if err != nil {
		return nil, err
	}
	_, cfg, err := media.CoverInfo(b)
	if err != nil {
		return nil, err
	}
	if min(cfg.Width, cfg.Height) < 64 || max(cfg.Width, cfg.Height) > 2048 {
		return nil, nil
	}
	return b, nil
}
