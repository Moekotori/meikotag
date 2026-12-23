package match

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"meikotag/internal/media"
)

func TestConfidenceAndAmbiguity(t *testing.T) {
	q := Query{Title: "Ａｌｐｈａ！", Artist: "北 山", Album: "海岸線", Millis: 211000, ISRC: "JP-ABC-12-34567"}
	candidate := Query{Title: "Alpha", Artist: "北山", Album: q.Album, Millis: 211150, ISRC: "jpabc1234567"}
	score := Compare(q, candidate)
	if score.Total != 100 || score.Warning != "" || !score.ExactISRC || score.DeltaMS != 150 {
		t.Fatal(score)
	}
	for name, change := range map[string]func(*Query){
		"duration":         func(c *Query) { c.Millis += 5000 },
		"missing duration": func(c *Query) { c.Millis = 0 },
		"artist":           func(c *Query) { c.Artist = "另一个人" },
		"album":            func(c *Query) { c.Album = "季節" },
		"live":             func(c *Query) { c.Title += " (Live)" },
		"challenge":        func(c *Query) { c.ISRC = "JPABC1234568" },
		"missing title":    func(c *Query) { c.Title = "" },
	} {
		c := candidate
		change(&c)
		list := []Candidate{{Query: c}}
		Rank(q, list)
		if _, r := Automatic(list, 90, false); r == "" || list[0].Score.Total >= 90 {
			t.Errorf("%s: %+v", name, list)
		}
	}
	if !variant("Song (Sped Up)", "Song (Slowed)") || !variant("Song (Extended)", "Song (Radio Edit)") {
		t.Fatal("different editions")
	}
	c := candidate
	c.ISRC = "---"
	q.ISRC = "..."
	if Compare(q, c).ExactISRC {
		t.Fatal("empty ISRC accepted")
	}
	q.ISRC = ""
	q.Album = ""
	other := candidate
	other.Album = "Alternate"
	list := []Candidate{{Query: other}, {Query: candidate}}
	Rank(q, list)
	if _, r := Automatic(list, 96, false); r == "" {
		t.Fatal("ambiguous edition auto-applied")
	}
	if _, r := Automatic(list, 96, true); r != "" {
		t.Fatal("identical lyric candidates", r)
	}
	guessed := FromTrack(media.Record{Summary: media.Summary{Path: "01 - 北山 - Alpha.flac", Millis: 211000}})
	if !guessed.FromName || guessed.Title != "Alpha" || guessed.Artist != "北山" {
		t.Fatal(guessed)
	}
	Rank(guessed, list)
	if _, r := Automatic(list, 90, true); r == "" {
		t.Fatal("inference must be reviewed")
	}
}

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func TestOnlyLyricsDoesNotRequestOtherScopes(t *testing.T) {
	c := NewClient()
	var mu sync.Mutex
	requests := 0
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		requests++
		var json string
		switch r.URL.Path {
		case "/api/search/get/web":
			json = `{"code":200,"result":{"songs":[{"id":1,"name":"Song","artists":[{"name":"Artist"}],"duration":211000}]}}`
		case "/api/search":
			json = "[]"
		case "/api/song/lyric":
			json = `{"code":200,"lrc":{"lyric":"[00:01.00]blue"},"tlyric":{"lyric":"[00:01.00]蓝"},"romalrc":{"lyric":"a"},"yrc":{"lyric":"[1000,1]x"}}`
		default:
			t.Errorf("unexpected URL %s", r.URL)
			json = "{}"
		}
		if strings.Contains(r.URL.String(), "private") || r.Body != nil {
			t.Errorf("extra data on %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(json)), Header: make(http.Header)}, nil
	})
	q := Query{Title: "Song", Artist: "Artist", Album: "private", Millis: 211000}
	r := c.Search(context.Background(), q, OnlyLyrics, nil)
	if r.Total != 2 || len(r.List) != 1 {
		t.Fatalf("%+v", r)
	}
	c.mu.Lock()
	clear(c.last)
	c.mu.Unlock()
	d := c.Resolve(context.Background(), r.List[0], OnlyLyrics)
	if len(d.Problems) != 0 || requests != 3 {
		t.Fatal(d.Problems, requests)
	}
	d.Cover = []byte("example")
	p := d.Values(OnlyLyrics, media.Tags{"LYRICS": {"old"}}, false, true)
	if p.ChangeCover || p.Tags.First("TITLE") != "" || p.Tags.First("LYRICS") != "" || len(p.Tags) != 3 {
		t.Fatal(p)
	}
	if p = d.Values(OnlyTags, nil, false, false); p.ChangeCover || len(p.Tags.LyricsKeys()) != 0 || p.Tags.First("TITLE") != "Song" {
		t.Fatal(p)
	}
	if p = d.Values(OnlyCover, nil, false, false); !p.ChangeCover || len(p.Tags) != 0 {
		t.Fatal(p)
	}
	if p = d.Values(All, nil, false, false); !p.ChangeCover || len(p.Tags.LyricsKeys()) != 4 {
		t.Fatal(p)
	}
}

func TestOnlineDiffHonorsTotalsAndExistingArtwork(t *testing.T) {
	r := media.Record{Tags: media.Tags{"TRACKNUMBER": {"01/12"}, "DISCNUMBER": {"1/2"}}, Cover: []byte("same")}
	d := Resolved{Candidate: Candidate{Tags: media.Tags{"TRACKNUMBER": {"1"}, "DISCNUMBER": {"2"}}}, Cover: []byte("same")}
	p := d.ForTrack(All, r, false)
	if p.ChangeCover || len(p.Tags) != 1 || p.Tags.First("DISCNUMBER") != "2/2" {
		t.Fatal(p)
	}
}

func TestVersionBase(t *testing.T) {
	for title, want := range map[string]string{
		"We Live Forever": "We Live Forever", "Live and Learn": "Live and Learn", "I Live For You": "I Live For You",
		"Deliver": "Deliver", "My Cover Story": "My Cover Story", "Only (Oliver)": "Only (Oliver)",
		"Song - Live": "Song", "Song_Inst.": "Song", "Song（翻唱）": "Song", "Song【Acoustic】": "Song",
		"Song (DJ Remix)": "Song", "Song (Live in Osaka)": "Song", "Song (feat. Oliver)": "Song (feat. Oliver)",
		"Song - Live at Tokyo": "Song", "Song - 2024 Remaster": "Song", "Song (Karaoke Version)": "Song",
		"Song (We Live Forever)": "Song (We Live Forever)", "Song (My Cover Story)": "Song (My Cover Story)",
		"We Live in Hope": "We Live in Hope", "Song - Live and Learn": "Song - Live and Learn",
	} {
		if got := VersionBase(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}
