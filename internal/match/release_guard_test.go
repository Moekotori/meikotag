package match

import (
	"meikotag/internal/media"
	"net/http"
	"testing"
)

func TestUnverifiedEditionFallback(t *testing.T) {
	ctx := t.Context()
	q := Query{IDs: EditionIDs{Release: "jp"}, Title: "Track", Artist: "Artist", Album: "Album", Millis: 200000}
	unknown := newCandidate(LRCLib, "unknown", q.Title, q.Artist, q.Album, q.Millis)
	unknown.Lyrics = "test"
	unknown.ArtURL = "https://example.invalid/cover.png"
	exact := newCandidate(MusicBrainz, "known", q.Title, q.Artist, q.Album, q.Millis)
	exact.Tags["MUSICBRAINZ_ALBUMID"] = []string{"jp"}
	items := []Candidate{unknown, exact}
	Rank(q, items)
	if _, why := Automatic(items[1:], 96, false); why == "" {
		t.Fatal("unverified fallback chosen")
	}
	winner, why := Automatic(items, 96, false)
	if why != "" || winner.Source != MusicBrainz {
		t.Fatal(why, winner.Source)
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected fallback request %s", r.URL.Hostname())
		return jsonReply(404, "{}")
	})
	d := c.Complete(ctx, Resolved{Candidate: winner}, items, All, 96, media.Record{}, true)
	if d.Candidate.Lyrics != "test" || len(d.Cover) > 0 {
		t.Fatal("fallback", d)
	}
	q.IDs = EditionIDs{Track: "existing", Release: "jp"}
	Rank(q, items)
	if _, why := Automatic(items, 96, false); why == "" {
		t.Fatal("unverified track chosen")
	}
}

func TestPinnedAndAmbiguousReleases(t *testing.T) {
	jp := `{"title":"Sky","id":"11111111-1111-4111-8111-111111111111","country":"JP","date":"2001-10-10"}`
	us := `{"title":"Sky","id":"22222222-2222-4222-8222-222222222222","country":"US","date":"2019-02-01"}`
	local := media.Record{Summary: media.Summary{Title: "Sun", Artist: "Blue", Album: "Sky", Millis: 180000}, Tags: media.Tags{"TITLE": {"Sun"}, "ARTIST": {"Blue"}, "ALBUM": {"Sky"}, "MUSICBRAINZ_ALBUMID": {"11111111-1111-4111-8111-111111111111"}}}
	for _, items := range []string{jp + "," + us, us + "," + jp} {
		c := NewClient()
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			if r.Host != "musicbrainz.org" {
				return jsonReply(200, `{"results":[],"result":{"songs":[]}}`)
			}
			return jsonReply(200, `{"recordings":[{"id":"33333333-3333-4333-8333-333333333333","title":"Sun","length":180000,"artist-credit":[{"name":"Blue"}],"releases":[`+items+`]}]}`)
		})
		ctx := t.Context()
		result := c.SearchBatch(ctx, FromTrack(local), OnlyTags, DefaultThreshold)
		d, reason := c.ResolveBatch(ctx, result.List, OnlyTags, DefaultThreshold, local, true)
		patch := d.ForTrack(OnlyTags, local, true)
		if reason != "" || patch.Tags.First("RELEASECOUNTRY") != "JP" || patch.Tags.First("DATE") != "2001-10-10" {
			t.Fatal(reason, patch.Tags)
		}
		next := NewClient()
		next.http.Transport = c.http.Transport
		c = next
		localQuery := FromTrack(local)
		localQuery.IDs = EditionIDs{}
		list, err := c.brainz(ctx, localQuery)
		if err != nil || len(list) != 2 {
			t.Fatal(err, list)
		}
		Rank(localQuery, list)
		if _, err := Automatic(list, 96, false); err == "" {
			t.Fatal("ambiguous edition selected")
		}
		if _, err := Automatic(list, 96, true); err != "" {
			t.Fatal("same recording, lyrics should still work", err)
		}
		localQuery.IDs.Release = "unrelated"
		Rank(localQuery, list)
		if _, err := Automatic(list, 96, false); err == "" {
			t.Fatal("existing ID ignored")
		}
		if p := (Resolved{Candidate: list[0]}).Values(OnlyTags, media.Tags{"MUSICBRAINZ_ALBUMID": {"other"}}, false, true); !p.Empty() {
			t.Fatal("mixed releases", p)
		}
	}
}
