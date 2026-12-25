package match

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func TestBatchConflictsBehindUnlabelledHit(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	for _, tc := range []struct {
		key    string
		lyrics bool
	}{
		{"MUSICBRAINZ_TRACKID", true}, {"MUSICBRAINZ_ALBUMID", false}, {"MUSICBRAINZ_RELEASETRACKID", false},
		{"MUSICBRAINZ_RELEASEGROUPID", false}, {"DISCOGS_RELEASE_ID", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			first := newCandidate(NetEase, "9", q.Title, q.Artist, q.Album, q.Millis)
			a := newCandidate(MusicBrainz, "1", q.Title, q.Artist, q.Album, q.Millis)
			b := newCandidate(MusicBrainz, "2", q.Title, q.Artist, q.Album, q.Millis)
			a.Tags[tc.key], b.Tags[tc.key] = []string{"one"}, []string{"two"}
			list := []Candidate{b, first, a}
			Rank(q, list)
			if _, why := Automatic(list, 96, tc.lyrics); why == "" {
				t.Error("different IDs hidden by the first source")
			}
			if !tc.lyrics {
				if _, why := Automatic(list, 96, true); why != "" {
					t.Error("release-only difference blocked recording lyrics", why)
				}
			}
			if len(Group(list)) != 2 {
				t.Error("conflicting editions grouped together")
			}
		})
	}
}

func TestBatchKnownIDDisambiguates(t *testing.T) {
	for _, tc := range []struct {
		pin EditionIDs
		key string
	}{
		{EditionIDs{Recording: "right"}, "MUSICBRAINZ_TRACKID"},
		{EditionIDs{Release: "right"}, "MUSICBRAINZ_ALBUMID"},
		{EditionIDs{Track: "right"}, "MUSICBRAINZ_RELEASETRACKID"},
	} {
		q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000, IDs: tc.pin}
		a := newCandidate(MusicBrainz, "a", q.Title, q.Artist, q.Album, q.Millis)
		b := newCandidate(MusicBrainz, "b", q.Title, q.Artist, q.Album, q.Millis)
		a.Tags[tc.key], b.Tags[tc.key] = []string{"wrong"}, []string{"right"}
		list := []Candidate{a, b}
		Rank(q, list)
		if chosen, why := Automatic(list, 96, false); why != "" || chosen.ID != "b" {
			t.Errorf("%s: chose %q, reason=%s", tc.key, chosen.ID, why)
		}
	}
}

func TestBatchRetryRetainsIdentityChecks(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000, IDs: EditionIDs{Recording: "local", Release: "pressing"}}
	c := NewClient()
	opt := Options{Routes: Routes{Tags: MusicBrainz}}
	for _, id := range []EditionIDs{{Recording: "other"}, {Recording: "local", Release: "other"}, {Recording: "local"}} {
		v := newCandidate(MusicBrainz, "1", q.Title, q.Artist, q.Album, q.Millis)
		v.IDs = id
		prior := Result{List: []Candidate{v}, Reports: []SourceReport{{Name: MusicBrainz, Count: 1}}}
		retry := c.SearchWith(t.Context(), q, OnlyTags, opt, &prior, nil)
		if len(retry.List) != 1 || retry.List[0].Score.Accepts(96, false) {
			t.Errorf("retry lost ID checks for %+v", id)
		}
	}
}

func TestBatchSmartSearchPastWrongEdition(t *testing.T) {
	q := Query{Title: "Tide (Orchard)", Artist: "Blue", Album: "Sea", Millis: 180000, IDs: EditionIDs{Release: "right"}}
	fn := func(_ context.Context, v Query) ([]Candidate, error) {
		id := "wrong"
		if v.Title == "Tide" {
			id = "right"
		}
		c := newCandidate(MusicBrainz, id, q.Title, q.Artist, q.Album, q.Millis)
		c.IDs.Release = id
		return []Candidate{c}, nil
	}
	c := NewClient()
	r := c.searchProviders(t.Context(), q, map[string]provider{MusicBrainz: fn}, Options{Smart: true}, searchGoal{OnlyTags, 96}, nil, nil)
	if len(r.List) != 2 || r.List[0].ID != "right" {
		t.Fatal("smart lookup stopped at untrusted edition", r.Reports)
	}
}

func TestBatchRoutedMissingSharedDetails(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	x := newCandidate(NetEase, "123", q.Title, q.Artist, q.Album, q.Millis)
	x.Score = Compare(q, q)
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		return jsonReply(200, `{"code":200,"songs":[]}`)
	})
	opt := Options{Routes: Routes{Tags: NetEase, Cover: NetEase}}
	p, err := c.ProposeRouted(t.Context(), media.Record{}, Result{List: []Candidate{x}}, TagsAndCover, opt, 96, true)
	if err != nil || !strings.Contains(p.Missing, "标签详情") || !strings.Contains(p.Missing, "封面") {
		t.Fatal("lost shared detail failure", p.Missing, err)
	}
}

func TestBatchDeferredCoverForExactISRC(t *testing.T) {
	c := NewClient()
	art := tinyArtwork(t)
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Hostname() {
		case "music.163.com":
			return jsonReply(200, `{"code":200,"result":{"songs":[]}}`)
		case "musicbrainz.org":
			return jsonReply(200, `{"recordings":[{"id":"rec","title":"Tide","length":180000,"artist-credit":[{"name":"Blue"}],"isrcs":["JPABC1234567"],"releases":[{"id":"album","title":"Sea"}]}]}`)
		case "itunes.apple.com":
			return jsonReply(200, `{"results":[{"trackId":123,"trackName":"Tide","artistName":"Blue","collectionName":"Sea","trackTimeMillis":180000,"artworkUrl100":"https://is1-ssl.mzstatic.com/image.png"}]}`)
		case "is1-ssl.mzstatic.com":
			return jsonReply(200, art)
		default:
			t.Errorf("unexpected search: %s", r.URL)
			return jsonReply(404, "")
		}
	})
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000, ISRC: "JPABC1234567"}
	r := c.SearchBatch(t.Context(), q, OnlyCover, 96)
	if len(r.List) != 1 || !r.List[0].Score.ExactISRC {
		t.Fatal("primary", r)
	}
	d, why := c.ResolveBatch(t.Context(), r.List, OnlyCover, 96, media.Record{}, true)
	if why != "" || string(d.Cover) != art || d.Candidate.Source != ITunes {
		t.Fatal("missing secondary artwork", why, d.SourceLabel(), d.Problems)
	}
}

func TestBatchConflictingRecordingTagsBlockLyrics(t *testing.T) {
	for _, tags := range []media.Tags{{"MUSICBRAINZ_TRACKID": {"one", "two"}}, {"ISRC": {"JPABC1234567", "JPABC1234568"}}} {
		q := FromTrack(media.Record{Summary: media.Summary{Title: "Tide", Artist: "Blue", Millis: 180000}, Tags: tags})
		list := []Candidate{newCandidate(LRCLib, "1", q.Title, q.Artist, "", q.Millis)}
		Rank(q, list)
		if _, reason := Automatic(list, 96, true); reason == "" || q.ReviewBeforeSearch(96) == "" {
			t.Fatal("ambiguous local recording approved", tags)
		}
	}
	q := FromTrack(media.Record{Summary: media.Summary{Title: "Tide", Artist: "Blue", Millis: 180000}, Tags: media.Tags{"MUSICBRAINZ_ALBUMID": {"one", "two"}}})
	list := []Candidate{newCandidate(LRCLib, "1", q.Title, q.Artist, "", q.Millis)}
	Rank(q, list)
	if _, why := Automatic(list, 96, true); why != "" {
		t.Fatal("only the release is ambiguous", why)
	}
}

func TestBatchFallbackChecksAllSources(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	base := newCandidate(MusicBrainz, "base", q.Title, q.Artist, q.Album, q.Millis)
	base.Score = Compare(q, q)
	one := newCandidate(LRCLib, "1", q.Title, q.Artist, q.Album, q.Millis)
	two := newCandidate(LRCLib, "2", q.Title, q.Artist, q.Album, q.Millis)
	one.ISRC, two.ISRC = "JPABC1234567", "JPABC1234568"
	one.Lyrics, two.Lyrics = "one", "two"
	list := []Candidate{one, two}
	Rank(q, list)
	d := NewClient().Complete(t.Context(), Resolved{Candidate: base}, list, OnlyLyrics, 96, media.Record{}, true)
	if d.Candidate.Lyrics != "" || !d.ambiguousFallback {
		t.Error("conflicting lyric picked from deferred sources", d.Candidate.ID)
	}
	base.ISRC, base.Score.ExactISRC = one.ISRC, true
	one.Album, one.Score = "Sea Deluxe", base.Score
	if fallbackRecording(base, one, 96) || !canSupplement(base, one, 96, true) {
		t.Error("recording ID used as proof of cover edition")
	}
}

func TestBatchLyricsProviderDoesNotReplaceAlbumTags(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	words := newCandidate(LRCLib, "l", q.Title, q.Artist, q.Album, q.Millis)
	words.Lyrics = "words"
	if (Resolved{Candidate: words}).Missing(All, media.Record{Summary: media.Summary{HasCover: true}}, true) != "标签详情" {
		t.Fatal("single-song lyrics result would incorrectly skip the next batch")
	}
	tags := newCandidate(ITunes, "i", q.Title, q.Artist, q.Album, q.Millis+1500)
	tags.Tags["DATE"] = []string{"2015"}
	local := media.Record{Summary: media.Summary{HasCover: true}, Tags: media.Tags{}}
	for n := 1; n <= 2; n++ {
		list := []Candidate{words, tags}[:n]
		Rank(q, list)
		d, why := NewClient().ResolveBatch(t.Context(), list, All, 96, local, true)
		p := d.ForTrack(All, local, true)
		if why != "" || p.Tags.First("LYRICS") != "words" {
			t.Fatal(why, p.Tags)
		}
		if n == 1 && (len(p.Tags) != 1 || d.Missing(All, local, true) != "标签详情") {
			t.Error("lyrics search marked tags complete", p.Tags, d.Missing(All, local, true))
		}
		if n == 2 && (p.Tags.First("DATE") != "2015" || d.Missing(All, local, true) != "") {
			t.Error("valid tags ignored for higher-scoring lyric", p.Tags)
		}
	}
}

func TestBatchSmartSearchUsesMinimum(t *testing.T) {
	q := Query{Title: "Tide (Orchard)", Artist: "Blue", Album: "Sea", Millis: 180000}
	fn := func(_ context.Context, v Query) ([]Candidate, error) {
		delta := int64(1500)
		if v.Title == "Tide" {
			delta = 0
		}
		return []Candidate{newCandidate(ITunes, v.Title, q.Title, q.Artist, q.Album, q.Millis+delta)}, nil
	}
	for attempts, minimum := range []int{99, 100} {
		r := NewClient().searchProviders(t.Context(), q, map[string]provider{ITunes: fn}, Options{Smart: true}, searchGoal{OnlyTags, minimum}, nil, nil)
		if len(r.List) != attempts+1 || r.List[0].Score.Total != minimum || len(r.Reports[0].Attempts) != attempts+1 {
			t.Fatal("unexpected smart search cutoff", minimum, r.Reports)
		}
	}
}

func TestBatchRoutedCoverReplacementConflictsWithTags(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	main := newCandidate(NetEase, "9", q.Title, q.Artist, q.Album, q.Millis)
	tags := newCandidate(MusicBrainz, "tags", q.Title, q.Artist, q.Album, q.Millis)
	cover := newCandidate(ITunes, "other", q.Title, q.Artist, q.Album, q.Millis)
	tags.ISRC, cover.ISRC = "JPABC1234567", "JPABC1234568"
	cover.ArtURL = "https://is1-ssl.mzstatic.com/image.png"
	list := []Candidate{main, tags, cover}
	Rank(q, list)
	// Outside the near-tie window, but eligible for a missing cover.
	list[2].Score.Total = 96
	c := NewClient()
	art := tinyArtwork(t)
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == "music.163.com" {
			return jsonReply(200, `{"code":200,"songs":[{"id":9}]}`)
		}
		return jsonReply(200, art)
	})
	opt := Options{Routes: Routes{Tags: MusicBrainz}}
	p, err := c.ProposeRouted(t.Context(), media.Record{}, Result{List: list}, TagsAndCover, opt, 96, true)
	if err != nil || p.Approved || !p.Patch.Empty() || p.Note != supplementConflict {
		t.Fatal("mismatched fallback cover with pinned label source", p.Note, p.Approved, err)
	}
}

func TestBatchTopLyricsSurviveTagLookup(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	words := newCandidate(LRCLib, "l", q.Title, q.Artist, q.Album, q.Millis)
	words.Lyrics = "chosen"
	tags := newCandidate(NetEase, "5", q.Title, q.Artist, q.Album, q.Millis+1500)
	list := []Candidate{words, tags}
	Rank(q, list)
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/song/lyric" {
			t.Error("repeated lyrics lookup on a weaker hit")
			return jsonReply(200, `{"code":200,"lrc":{"lyric":"lower"}}`)
		}
		return jsonReply(200, `{"code":200,"songs":[{"id":5,"no":2}]}`)
	})
	d, why := c.ResolveBatch(t.Context(), list, All, 96, media.Record{Summary: media.Summary{HasCover: true}}, true)
	if why != "" || d.LyricsFrom != LRCLib || d.Candidate.Lyrics != "chosen" || d.Candidate.Tags.First("TRACKNUMBER") != "2" {
		t.Error(why, d.SourceLabel(), d.Candidate.Lyrics, d.Candidate.Tags)
	}
}

func TestBatchInlineWordsDoNotConsumeCoverBudget(t *testing.T) {
	q := Query{Title: "Tide", Artist: "Blue", Album: "Sea", Millis: 180000}
	base := newCandidate(MusicBrainz, "base", q.Title, q.Artist, q.Album, q.Millis)
	base.Score = Compare(q, q)
	first := newCandidate(NetEase, "1", q.Title, q.Artist, q.Album, q.Millis)
	second := newCandidate(NetEase, "2", q.Title, q.Artist, q.Album, q.Millis)
	artwork := newCandidate(ITunes, "art", q.Title, q.Artist, q.Album, q.Millis)
	artwork.ArtURL = "https://is1-ssl.mzstatic.com/image.png"
	words := newCandidate(LRCLib, "3", q.Title, q.Artist, q.Album, q.Millis)
	words.Lyrics = "ready"
	list := []Candidate{artwork, first, second, words}
	for i := range list {
		list[i].Score = base.Score
	}
	c := NewClient()
	art := tinyArtwork(t)
	requests := 0
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Hostname() == "is1-ssl.mzstatic.com" {
			return jsonReply(200, art)
		}
		return jsonReply(200, `{"code":200,"nolyric":true}`)
	})
	d := c.Complete(t.Context(), Resolved{Candidate: base}, list, All, 96, media.Record{}, true)
	if requests > 3 || d.Candidate.Lyrics != "ready" || string(d.Cover) != art {
		t.Fatalf("requests=%d, lyrics=%q, cover=%d", requests, d.Candidate.Lyrics, len(d.Cover))
	}
}
