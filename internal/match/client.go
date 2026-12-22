package match

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"meikotag/internal/media"
)

const (
	NetEase     = "网易云音乐"
	LRCLib      = "LRCLIB"
	MusicBrainz = "MusicBrainz"
	ITunes      = "iTunes"
	All         = "all"
	OnlyLyrics  = "lyrics"
	OnlyTags    = "tags"
	OnlyCover   = "cover"
)

type Client struct {
	http      *http.Client
	mu        sync.Mutex
	last      map[string]time.Time
	cache     map[string]entry
	flights   map[string]*request
	pacers    map[string]chan struct{}
	bodies    map[string]bodyEntry
	bodyBytes int
}
type entry struct {
	until time.Time
	list  []Candidate
}

func NewClient() *Client {
	return &Client{http: &http.Client{Timeout: 5500 * time.Millisecond, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" || !allowed(r.URL.Hostname()) {
			return errors.New("无效的服务重定向")
		}
		return nil
	}}, last: map[string]time.Time{}, cache: map[string]entry{}, flights: make(map[string]*request), pacers: make(map[string]chan struct{}), bodies: make(map[string]bodyEntry)}
}
func allowed(host string) bool {
	switch host {
	case "music.163.com", "lrclib.net", "musicbrainz.org", "itunes.apple.com", "coverartarchive.org", "archive.org":
		return true
	}
	return strings.HasSuffix(host, ".archive.org") || strings.HasSuffix(host, ".music.126.net")
}
func (c *Client) wait(ctx context.Context, host string) error {
	var wait time.Duration
	switch host {
	case "musicbrainz.org":
		wait = 1100 * time.Millisecond
	case "itunes.apple.com":
		wait = 3100 * time.Millisecond
	case "music.163.com":
		wait = 300 * time.Millisecond
	default:
		wait = 180 * time.Millisecond
	}
	c.mu.Lock()
	gate := c.pacers[host]
	if gate == nil {
		gate = make(chan struct{}, 1)
		c.pacers[host] = gate
	}
	c.mu.Unlock()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		c.mu.Lock()
		left := wait - time.Since(c.last[host])
		if left <= 0 {
			c.last[host] = time.Now()
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(left):
		}
	}
}
func (c *Client) fetch(ctx context.Context, path string, limit int64) ([]byte, error) {
	return c.fetchPaced(ctx, path, limit, "")
}

// reservedHost is only set after the detail queue acquires that host's
// normal time slot. A redirect or URL with a different host cannot use it.
func (c *Client) fetchPaced(ctx context.Context, path string, limit int64, reservedHost string) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", path, nil)
	if e != nil {
		return nil, e
	}
	if req.URL.Scheme != "https" || !allowed(req.URL.Hostname()) {
		return nil, errors.New("无效的数据地址")
	}
	if req.URL.Hostname() != reservedHost {
		if e = c.wait(ctx, req.URL.Hostname()); e != nil {
			return nil, e
		}
	}
	req.Header.Set("User-Agent", "MeikoTag/0.1 (desktop music tag editor)")
	if req.URL.Host == "music.163.com" {
		req.Header.Set("Referer", "https://music.163.com/")
	}
	res, e := c.http.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("连接失败或请求超时")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable {
		delay := res.Header.Get("Retry-After")
		seconds, _ := strconv.Atoi(delay)
		if deadline, err := http.ParseTime(delay); err == nil {
			seconds = int(time.Until(deadline).Seconds()) + 1
		}
		if seconds <= 0 {
			seconds = 3
		}
		c.mu.Lock()
		c.last[req.URL.Hostname()] = time.Now().Add(time.Duration(min(seconds, 120)) * time.Second)
		c.mu.Unlock()
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, errors.New("结果过大")
	}
	return b, nil
}
func (c *Client) json(ctx context.Context, path string, out any) error {
	b, e := c.get(ctx, path, 5<<20)
	if e != nil {
		return e
	}
	if json.Unmarshal(b, out) != nil {
		return errors.New("服务返回了无法识别的数据")
	}
	return nil
}

type Result struct {
	List            []Candidate
	Problems        []string
	Finished, Total int
}
type provider func(context.Context, Query) ([]Candidate, error)

func (c *Client) lookup(ctx context.Context, name string, q Query, fn provider) ([]Candidate, error) {
	key := name + "\x00" + q.Title + "\x00" + q.Artist + "\x00" + q.Album + "\x00" + q.ISRC
	c.mu.Lock()
	v, ok := c.cache[key]
	c.mu.Unlock()
	if ok && v.until.After(time.Now()) {
		return slices.Clone(v.list), nil
	}
	list, err := fn(ctx, q)
	cost := 0
	for _, item := range list {
		cost += len(item.Lyrics) + len(item.Title) + len(item.Artist) + len(item.Album)
	}
	if err == nil && len(list) != 0 && len(list) <= 128 && cost <= 128<<10 {
		c.mu.Lock()
		if len(c.cache) >= 48 {
			clear(c.cache)
		}
		c.cache[key] = entry{time.Now().Add(10 * time.Minute), slices.Clone(list)}
		c.mu.Unlock()
	}
	return list, err
}
func (c *Client) Search(ctx context.Context, q Query, scope string, update func(Result)) Result {
	if strings.TrimSpace(q.Title) == "" || utf8.RuneCountInString(q.Title+q.Artist) > 512 {
		return Result{Problems: []string{"请输入有效的曲名和艺术家"}}
	}
	providers := map[string]provider{NetEase: c.netease}
	if scope == OnlyLyrics || scope == All {
		providers[LRCLib] = c.lrclib
	}
	if scope != OnlyLyrics {
		providers[MusicBrainz] = c.brainz
	}
	if scope == All || scope == OnlyTags {
		providers[ITunes] = c.itunes
	}
	return c.search(ctx, q, providers, update)
}
func (c *Client) search(ctx context.Context, q Query, providers map[string]provider, update func(Result)) Result {
	type part struct {
		name string
		list []Candidate
		err  error
	}
	jobs := make(chan part, len(providers))
	for name, fn := range providers {
		go func() { items, e := c.lookup(ctx, name, q, fn); jobs <- part{name, items, e} }()
	}
	out := Result{Total: len(providers)}
	for range providers {
		select {
		case <-ctx.Done():
			return out
		case p := <-jobs:
			out.Finished++
			if p.err != nil {
				out.Problems = append(out.Problems, p.name+" · "+p.err.Error())
			}
			out.List = append(out.List, p.list...)
			if update != nil || out.Finished == out.Total {
				Rank(q, out.List)
			}
			if update != nil {
				update(Result{slices.Clone(out.List), slices.Clone(out.Problems), out.Finished, out.Total})
			}
		}
	}
	return out
}

func set(t media.Tags, k, v string) {
	if strings.TrimSpace(v) != "" {
		t[k] = []string{v}
	}
}
func numeric(t media.Tags, k string, n int) {
	if n > 0 {
		set(t, k, strconv.Itoa(n))
	}
}
func newCandidate(source, id, title, artist, album string, ms int64) Candidate {
	tags := media.Tags{}
	set(tags, "TITLE", title)
	set(tags, "ARTIST", artist)
	set(tags, "ALBUM", album)
	return Candidate{Source: source, ID: id, Query: Query{Title: title, Artist: artist, Album: album, Millis: ms}, Tags: tags}
}
func queryURL(root string, params map[string]string) string {
	q := url.Values{}
	for k, v := range params {
		if v != "" {
			q.Set(k, v)
		}
	}
	return root + "?" + q.Encode()
}
func (c *Client) lrclib(ctx context.Context, q Query) ([]Candidate, error) {
	var data []struct {
		ID                                                          int64
		TrackName, AlbumName, ArtistName, SyncedLyrics, PlainLyrics string
		Duration                                                    float64
	}
	if e := c.json(ctx, queryURL("https://lrclib.net/api/search", map[string]string{"track_name": q.Title, "artist_name": q.Artist}), &data); e != nil {
		return nil, e
	}
	var out []Candidate
	for _, s := range data {
		if s.SyncedLyrics == "" && s.PlainLyrics == "" {
			continue
		}
		item := newCandidate(LRCLib, strconv.FormatInt(s.ID, 10), s.TrackName, s.ArtistName, s.AlbumName, int64(s.Duration*1000))
		item.Lyrics = s.SyncedLyrics
		if item.Lyrics == "" {
			item.Lyrics = s.PlainLyrics
		}
		out = append(out, item)
	}
	return out, nil
}
func (c *Client) itunes(ctx context.Context, q Query) ([]Candidate, error) {
	var data struct {
		Results []struct {
			TrackID, TrackTimeMillis                                                                   int64
			TrackNumber, DiscNumber                                                                    int
			TrackName, ArtistName, CollectionName, ReleaseDate, PrimaryGenreName, CollectionArtistName string
		}
	}
	region := "US"
	for _, r := range q.Title + q.Artist {
		if unicode.In(r, unicode.Katakana, unicode.Hiragana) {
			region = "JP"
			break
		}
		if unicode.Is(unicode.Han, r) {
			region = "TW"
		}
	}
	path := queryURL("https://itunes.apple.com/search", map[string]string{"media": "music", "entity": "song", "limit": "12", "term": strings.TrimSpace(q.Title + " " + q.Artist), "country": region})
	if e := c.json(ctx, path, &data); e != nil {
		return nil, e
	}
	var out []Candidate
	for _, s := range data.Results {
		item := newCandidate(ITunes, strconv.FormatInt(s.TrackID, 10), s.TrackName, s.ArtistName, s.CollectionName, s.TrackTimeMillis)
		set(item.Tags, "DATE", strings.Split(s.ReleaseDate, "T")[0])
		set(item.Tags, "GENRE", s.PrimaryGenreName)
		set(item.Tags, "ALBUMARTIST", s.CollectionArtistName)
		numeric(item.Tags, "TRACKNUMBER", s.TrackNumber)
		numeric(item.Tags, "DISCNUMBER", s.DiscNumber)
		out = append(out, item)
	}
	return out, nil
}

type credit struct{ Name, Joinphrase string }

func credited(names []credit) string {
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n.Name + n.Joinphrase)
	}
	return strings.TrimSpace(b.String())
}
func (c *Client) brainz(ctx context.Context, q Query) ([]Candidate, error) {
	var data struct {
		Recordings []struct {
			ID, Title string
			Length    int64
			ISRCs     []string
			Credit    []credit `json:"artist-credit"`
			Releases  []struct {
				ID, Title, Date, Status, Country string
				Credit                           []credit `json:"artist-credit"`
				Media                            []struct {
					Position int
					Track    []struct{ Number string }
				}
			}
		}
	}
	query := "recording:" + strconv.Quote(q.Title)
	if q.Artist != "" {
		query += " AND artist:" + strconv.Quote(q.Artist)
	}
	path := queryURL("https://musicbrainz.org/ws/2/recording/", map[string]string{"query": query, "fmt": "json", "limit": "10"})
	if e := c.json(ctx, path, &data); e != nil {
		return nil, e
	}
	var out []Candidate
	for _, s := range data.Recordings {
		if len(s.Releases) == 0 {
			continue
		}
		release := s.Releases[0]
		for _, r := range s.Releases {
			if q.Album != "" && similarity(q.Album, r.Title) > similarity(q.Album, release.Title) {
				release = r
			}
		}
		item := newCandidate(MusicBrainz, s.ID+"/"+release.ID, s.Title, credited(s.Credit), release.Title, s.Length)
		set(item.Tags, "ALBUMARTIST", credited(release.Credit))
		set(item.Tags, "DATE", release.Date)
		set(item.Tags, "MUSICBRAINZ_TRACKID", s.ID)
		set(item.Tags, "MUSICBRAINZ_ALBUMID", release.ID)
		set(item.Tags, "RELEASECOUNTRY", release.Country)
		if len(s.ISRCs) > 0 {
			item.ISRC = s.ISRCs[0]
			for _, isrc := range s.ISRCs {
				if canonical(q.ISRC) == canonical(isrc) {
					item.ISRC = isrc
				}
			}
			set(item.Tags, "ISRC", item.ISRC)
		}
		if len(release.Media) > 0 {
			numeric(item.Tags, "DISCNUMBER", release.Media[0].Position)
			if len(release.Media[0].Track) > 0 {
				set(item.Tags, "TRACKNUMBER", release.Media[0].Track[0].Number)
			}
		}
		if len(release.ID) == 36 {
			item.ArtURL = "https://coverartarchive.org/release/" + release.ID + "/front-1200"
		}
		out = append(out, item)
	}
	return out, nil
}
