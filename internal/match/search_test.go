package match

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"meikotag/internal/media"
)

func jsonReply(status int, text string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(text)), Header: make(http.Header)}, nil
}

func TestCombinedTrackTotals(t *testing.T) {
	r := Resolved{Candidate: Candidate{Tags: media.Tags{"TRACKNUMBER": {"2"}, "TRACKTOTAL": {"12"}, "DISCNUMBER": {"1"}, "DISCTOTAL": {"2"}}}}
	tags := media.Tags{"TRACKNUMBER": {"02/10"}, "DISCNUMBER": {"1/2"}}
	p := r.Values(OnlyTags, tags, false, false)
	if len(p.Tags) != 1 || p.Tags.First("TRACKNUMBER") != "2/12" {
		t.Fatal(p)
	}
	if p = r.Values(OnlyTags, tags, false, true); !p.Empty() {
		t.Fatal("overwrote existing totals", p)
	}
}

func TestRetryKeepsEarlierPartialResult(t *testing.T) {
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		return jsonReply(429, "")
	})
	q := Query{Title: "Sun", Artist: "Blue"}
	first := Result{Reports: []SourceReport{{Name: NetEase, Count: 1, Error: "timeout"}, {Name: LRCLib}}, List: []Candidate{{Source: NetEase, ID: "137", Query: q}}}
	second := c.SearchWith(t.Context(), q, OnlyLyrics, Options{}, &first, nil)
	if len(second.List) != 1 || second.List[0].ID != "137" || len(second.Failed()) != 1 {
		t.Fatal(second)
	}
}

func TestPartialRetryAndGrouping(t *testing.T) {
	c := NewClient()
	var mu sync.Mutex
	calls := map[string]int{}
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[r.Host]++
		if r.Host == "music.163.com" {
			if calls[r.Host] == 1 {
				return jsonReply(429, "")
			}
			return jsonReply(200, `{"code":200,"result":{"songs":[{"id":1,"name":"Ocean","artists":[{"name":"Sky"}],"duration":100000,"album":{"name":"Sea"}}]}}`)
		}
		return jsonReply(200, `[{"id":2,"trackName":"Ocean","artistName":"Sky","albumName":"Sea","duration":101,"syncedLyrics":"[00:01]hello"}]`)
	})
	query := Query{Title: "Ocean", Artist: "Sky", Album: "Sea", Millis: 100000}
	opt := Options{Smart: true}
	first := c.SearchWith(t.Context(), query, OnlyLyrics, opt, nil, nil)
	if len(first.Failed()) != 1 || len(first.List) != 1 || calls["music.163.com"] != 1 {
		t.Fatal(first, calls)
	}
	clear(c.last)
	clear(c.cache)
	second := c.SearchWith(t.Context(), query, OnlyLyrics, opt, &first, nil)
	if second.Finished != 2 || len(second.List) != 2 || calls["lrclib.net"] != 1 || calls["music.163.com"] != 2 || len(second.Problems) != 0 {
		t.Fatal(second, calls)
	}
	if len(Group(second.List)) != 1 {
		t.Fatal("did not group identical release")
	}
	second.List[1].Title += " (Live)"
	if len(Group(second.List)) != 2 {
		t.Fatal("merged versions")
	}
	if len(first.List) != 1 || len(first.Failed()) != 1 {
		t.Fatal("mutated prior results")
	}
}

func TestRoutedPatchRequiresSameRecording(t *testing.T) {
	q := Query{Title: "Ocean", Artist: "Sky", Album: "Tide", Millis: 90000}
	labels := newCandidate(MusicBrainz, "one", q.Title, q.Artist, q.Album, q.Millis)
	words := newCandidate(LRCLib, "two", q.Title, q.Artist, q.Album, q.Millis)
	words.Lyrics = "[00:00]Sea"
	opts := Options{Routes: Routes{Tags: MusicBrainz, Lyrics: LRCLib, Cover: MusicBrainz}}
	items := []Candidate{labels, words}
	Rank(q, items)
	c := NewClient()
	patch, why, err := c.RoutedPatch(t.Context(), media.Record{}, Result{List: items}, All, opts, 96, false)
	if err != nil || patch.Tags.First("TITLE") != "Ocean" || patch.Tags.First("LYRICS") != words.Lyrics {
		t.Fatal(patch, why, err)
	}
	items[1].Millis += 3000
	Rank(q, items)
	if chosen, why := opts.Routes.pick(items, All, opts, 90); len(chosen) > 0 || why == "" {
		t.Fatal("merged conflicting recordings", chosen)
	}
}
func TestSupplementalQuery(t *testing.T) {
	c := NewClient()
	q := Query{Title: "Storm (Live)", Artist: "Sky feat. Moon", Album: "Autumn"}
	list, log := c.searchSource(t.Context(), "test", func(ctx context.Context, v Query) ([]Candidate, error) {
		if v.Title == "Storm" && v.Artist == "" {
			return []Candidate{{ID: "1", Query: Query{Title: "Storm", Artist: q.Artist}}}, nil
		}
		return nil, nil
	}, q, true)
	if len(log.Attempts) < 3 || len(list) != 1 {
		t.Fatal(log, list)
	}
	Rank(q, list)
	if _, reason := Automatic(list, 90, false); reason == "" {
		t.Fatal("simplified search hid version conflict")
	}
}
func TestAlbumAndLyricsProviders(t *testing.T) {
	c := NewClient()
	const mbid = "aaaabbbb-1111-2222-3333-444455556666"
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/search":
			return jsonReply(200, `{"results":[{"collectionId":1,"collectionName":"Ocean","trackCount":2,"artistName":"Sea"}]}`)
		case "/lookup":
			return jsonReply(200, `{"results":[{"collectionId":1},{"collectionId":1,"trackId":8,"trackName":"Last","trackNumber":1,"discNumber":2},{"collectionId":1,"trackId":7,"trackName":"First","trackNumber":2,"discNumber":1}]}`)
		case "/ws/2/release/":
			return jsonReply(200, fmt.Sprintf(`{"releases":[{"id":"%s","title":"Sea","artist-credit":[{"name":"Sky"}],"track-count":1}]}`, mbid))
		case "/ws/2/release/" + mbid:
			return jsonReply(200, `{"media":[{"position":1,"tracks":[{"position":1,"title":"Wave","recording":{"id":"rec","length":321,"artist-credit":[{"name":"Bird"}]}}]}]}`)
		case "/soso/fcgi-bin/client_search_cp":
			return jsonReply(200, `{"code":0,"data":{"song":{"list":[{"songid":123,"songmid":"abc","songname":"Ocean","singer":[{"name":"Bird"}],"interval":90}]}}}`)
		case "/lyric/fcgi-bin/fcg_query_lyric_new.fcg":
			return jsonReply(200, `{"code":0,"lyric":"[00:03]sea","trans":"[00:03]海"}`)
		case "/amll-dev/amll-ttml-db/refs/heads/main/qq-lyrics/123.ttml":
			return jsonReply(200, `<tt><body><div><p begin="1s"><span>Hi</span></p></div></body></tt>`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			return jsonReply(404, "")
		}
	})
	for _, src := range []string{ITunes, MusicBrainz} {
		albums, err := c.Albums(t.Context(), src, "Ocean", "US")
		if err != nil || len(albums) != 1 {
			t.Fatal(albums, err)
		}
		clear(c.last)
		tracks, err := c.AlbumTracks(t.Context(), albums[0])
		if err != nil || len(tracks) != albums[0].Count {
			t.Fatal(tracks, err)
		}
		if src == ITunes && (tracks[0].Title != "First" || tracks[1].Tags.First("DISCNUMBER") != "2") {
			t.Fatal(tracks)
		}
		if src == MusicBrainz && (tracks[0].Millis != 321 || tracks[0].Tags.First("ALBUMARTIST") != "Sky" || tracks[0].Artist != "Bird") {
			t.Fatal(tracks)
		}
	}
	hits, err := c.qq(t.Context(), Query{Title: "Ocean"})
	if err != nil || len(hits) != 1 {
		t.Fatal(hits, err)
	}
	clear(c.last)
	d := c.ResolveWith(t.Context(), hits[0], OnlyLyrics, Options{AMLL: true})
	if d.WordSource != AMLL || !strings.Contains(d.Candidate.WordLyrics, "<tt>") || d.Candidate.Translation != "[00:03]海" {
		t.Fatal(d)
	}
}

// Optional smoke test, always using public fixed keywords and no local metadata.
func TestPublicProviders(t *testing.T) {
	if os.Getenv("MEIKOTAG_PUBLIC_SEARCH") != "1" {
		t.Skip("opt-in network check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 11*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, name := range []string{QQ, MusicBrainz, ITunes, AMLL} {
		wg.Go(func() {
			c := NewClient()
			switch name {
			case QQ:
				items, err := c.qq(ctx, Query{Title: "Coldplay"})
				if err != nil || len(items) == 0 {
					t.Errorf("QQ search: %v (%d)", err, len(items))
					return
				}
				d := c.Resolve(ctx, items[0], OnlyLyrics)
				t.Logf("QQ results %d, lyrics bytes %d, details %v", len(items), len(d.Candidate.Lyrics), d.Problems)
			case AMLL:
				body, err := c.FetchAMLL(ctx, Candidate{Source: NetEase, ID: "186016"})
				t.Logf("AMLL bytes %d, %v", len(body), err)
			default:
				list, err := c.Albums(ctx, name, "Parachutes", "US")
				if err != nil || len(list) == 0 {
					t.Errorf("%s: %v (%d)", name, err, len(list))
					return
				}
				tracks, err := c.AlbumTracks(ctx, list[0])
				if err != nil || len(tracks) == 0 {
					t.Errorf("%s details: %v", name, err)
					return
				}
				pic, err := c.AlbumCover(ctx, list[0])
				t.Logf("%s albums %d, tracks %d, cover bytes %d, %v", name, len(list), len(tracks), len(pic), err)
			}
		})
	}
	wg.Wait()
}
