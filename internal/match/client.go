package match

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"meikotag/internal/media"
)

const (
	NetEase      = "网易云音乐"
	LRCLib       = "LRCLIB"
	MusicBrainz  = "MusicBrainz"
	ITunes       = "iTunes"
	All          = "all"
	OnlyLyrics   = "lyrics"
	OnlyTags     = "tags"
	OnlyCover    = "cover"
	TagsAndCover = "tags-cover"
)

type Client struct {
	http          *http.Client
	mu            sync.Mutex
	last          map[string]time.Time
	lanes         map[string]*hostLane
	slots         chan struct{}
	pending       map[requestKey]*pendingRead
	cache         map[string]entry
	covers        []coverEntry
	bodies        map[requestKey]bodyEntry
	bodyBytes     int
	portraitRetry time.Time
}
type entry struct {
	until time.Time
	list  []Candidate
}

type responseStatus int

func (s responseStatus) Error() string { return fmt.Sprintf("HTTP %d", int(s)) }

const serviceAgent = "MeikoTag/0.1 ( https://github.com/Moekotori/meikotag )"

func NewClient() *Client {
	return &Client{http: &http.Client{Timeout: 5500 * time.Millisecond, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != "https" || !allowed(r.URL.Hostname()) {
			return errors.New("无效的服务重定向")
		}
		return nil
	}},
		last: make(map[string]time.Time), lanes: make(map[string]*hostLane),
		slots: make(chan struct{}, maxRequests), pending: make(map[requestKey]*pendingRead),
		bodies: make(map[requestKey]bodyEntry), cache: make(map[string]entry),
	}
}
func allowed(host string) bool {
	switch host {
	case "api.deezer.com", "cdn-images.dzcdn.net", "c.y.qq.com", "y.gtimg.cn", "raw.githubusercontent.com", "i.discogs.com", "i.discogsusercontent.com":
		return true
	case "music.163.com", "lrclib.net", "musicbrainz.org", "itunes.apple.com", "coverartarchive.org", "archive.org":
		return true
	}
	return strings.HasSuffix(host, ".archive.org") || strings.HasSuffix(host, ".music.126.net") || strings.HasSuffix(host, ".mzstatic.com")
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
	if req.URL.Scheme != "https" || !allowed(req.URL.Hostname()) || req.URL.Hostname() == "raw.githubusercontent.com" && !strings.HasPrefix(req.URL.Path, "/amll-dev/amll-ttml-db/refs/heads/main/") {
		return nil, errors.New("无效的数据地址")
	}
	if req.URL.Hostname() != reservedHost {
		if e = c.wait(ctx, req.URL.Hostname()); e != nil {
			return nil, e
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c.slots <- struct{}{}:
	}
	defer func() { <-c.slots }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", serviceAgent)
	if req.URL.Host == "music.163.com" {
		req.Header.Set("Referer", "https://music.163.com/")
	}
	if req.URL.Host == "c.y.qq.com" {
		req.Header.Set("Referer", "https://y.qq.com/")
	}
	client := c.http
	// Explicit release requests may return large track lists or traverse
	// archive CDNs. Leave the short automatic-search timeout intact.
	if manual, _ := ctx.Value(albumRequest{}).(bool); manual && client.Timeout < 20*time.Second {
		longer := *client
		longer.Timeout = 20 * time.Second
		client = &longer
	}
	res, e := client.Do(req)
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
		return nil, responseStatus(res.StatusCode)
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
	Reports         []SourceReport
	List            []Candidate
	Problems        []string
	Finished, Total int
}
type provider func(context.Context, Query) ([]Candidate, error)

// Retain typical catalog replies, never a provider's multi-MiB lyric dump.
// searchSource only ranges over this slice, scoring separate value copies.
func cacheable(list []Candidate) bool {
	if len(list) == 0 || len(list) > 128 {
		return false
	}
	budget := 256 << 10
	for i := range list {
		x := &list[i]
		budget -= len(x.ID) + len(x.Title) + len(x.Artist) + len(x.Album) + len(x.ISRC) + len(x.ArtURL)
		budget -= len(x.Lyrics) + len(x.Translation) + len(x.Romanization) + len(x.WordLyrics)
		for k, values := range x.Tags {
			budget -= len(k)
			for _, v := range values {
				budget -= len(v)
			}
		}
		if budget < 0 {
			return false
		}
	}
	return true
}

func (c *Client) lookup(ctx context.Context, name string, q Query, fn provider) ([]Candidate, error) {
	key := name + "\x00" + q.Title + "\x00" + q.Artist + "\x00" + q.Album + "\x00" + q.ISRC
	if name == MusicBrainz {
		key += "\x00" + q.IDs.Release + "\x00" + q.IDs.Track + "\x00" + q.IDs.Recording
	}
	c.mu.Lock()
	v, ok := c.cache[key]
	c.mu.Unlock()
	if ok && v.until.After(time.Now()) {
		return v.list, nil
	}
	list, err := fn(ctx, q)
	if err == nil && cacheable(list) {
		c.mu.Lock()
		if _, exists := c.cache[key]; !exists && len(c.cache) >= 48 {
			var oldest string
			for k, v := range c.cache {
				if oldest == "" || v.until.Before(c.cache[oldest].until) {
					oldest = k
				}
			}
			delete(c.cache, oldest)
		}
		c.cache[key] = entry{time.Now().Add(10 * time.Minute), list}
		c.mu.Unlock()
	}
	return list, err
}
func (c *Client) Search(ctx context.Context, q Query, scope string, update func(Result)) Result {
	return c.SearchWith(ctx, q, scope, Options{}, nil, update)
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
			TrackID, TrackTimeMillis                                                                                  int64
			TrackNumber, DiscNumber                                                                                   int
			TrackName, ArtistName, CollectionName, ReleaseDate, PrimaryGenreName, CollectionArtistName, ArtworkURL100 string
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
		item.ArtURL = strings.Replace(s.ArtworkURL100, "100x100bb", "1200x1200bb", 1)
		set(item.Tags, "DATE", strings.Split(s.ReleaseDate, "T")[0])
		set(item.Tags, "GENRE", s.PrimaryGenreName)
		set(item.Tags, "ALBUMARTIST", s.CollectionArtistName)
		numeric(item.Tags, "TRACKNUMBER", s.TrackNumber)
		numeric(item.Tags, "DISCNUMBER", s.DiscNumber)
		out = append(out, item)
	}
	return out, nil
}

type credit struct {
	Name, Joinphrase string
	Artist           struct{ ID, Name string }
}

func credited(names []credit) string {
	var b strings.Builder
	for _, n := range names {
		if n.Name == "" {
			n.Name = n.Artist.Name
		}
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
			Releases  []searchRelease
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
	// Inspect pins before applying the display limit. A compilation-heavy
	// first hit can otherwise crowd out the exact recording or track.
	if q.IDs.Track != "" || q.IDs.Release != "" || q.IDs.Recording != "" {
		best, at := 0, 0
		for i, s := range data.Recordings {
			if differentID(s.ID, q.IDs.Recording) {
				continue
			}
			rank := 0
			for _, r := range s.Releases {
				rank = max(rank, r.pinned(q.IDs))
			}
			if q.IDs.Recording != "" && strings.EqualFold(q.IDs.Recording, s.ID) {
				rank++
			}
			if rank > best {
				best, at = rank, i
			}
		}
		if at != 0 {
			first := data.Recordings[at]
			copy(data.Recordings[1:at+1], data.Recordings[:at])
			data.Recordings[0] = first
		}
	}
	var out []Candidate
	for _, s := range data.Recordings {
		if len(s.Releases) == 0 {
			continue
		}
		// Keep equally plausible editions visible. Never let API order choose
		// a release, even if the result list is later truncated.
		best := -1
		var indices []int
		for i, r := range s.Releases {
			if r.ID == "" {
				continue
			}
			rank := r.pinned(q.IDs)
			if rank == 0 && q.Album != "" {
				rank = similarity(q.Album, r.Title)
			}
			if rank < best {
				continue
			}
			if rank > best {
				indices = indices[:0]
				best = rank
			}
			indices = append(indices, i)
		}
		for _, i := range indices {
			release := s.Releases[i]
			item := newCandidate(MusicBrainz, s.ID+"/"+release.ID, s.Title, credited(s.Credit), release.Title, s.Length)
			set(item.Tags, "ALBUMARTIST", credited(release.Credit))
			addArtists(item.Tags, "MUSICBRAINZ_ARTISTID", s.Credit)
			addArtists(item.Tags, "MUSICBRAINZ_ALBUMARTISTID", release.Credit)
			set(item.Tags, "DATE", release.Date)
			set(item.Tags, "MUSICBRAINZ_TRACKID", s.ID)
			set(item.Tags, "MUSICBRAINZ_ALBUMID", release.ID)
			set(item.Tags, "MUSICBRAINZ_RELEASEGROUPID", release.Group.ID)
			set(item.Tags, "RELEASECOUNTRY", release.Country)
			item.ISRC = uniqueISRC(s.ISRCs, q.ISRC)
			set(item.Tags, "ISRC", item.ISRC)
			slots := positions(release.Media, q.IDs.Track)
			if len(release.ID) == 36 {
				item.ArtURL = "https://coverartarchive.org/release/" + release.ID + "/front-1200"
			}
			item.ambiguousRelease = len(indices) > 1
			for _, slot := range slots {
				out = append(out, slot.apply(item, len(slots) == 1))
				if len(out) >= 36 {
					return out, nil
				}
			}
		}
	}
	return out, nil
}
