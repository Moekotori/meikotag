package match

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestRepeatedReleaseTrackSelection(t *testing.T) {
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		return jsonReply(200, `{"recordings":[{"id":"same","title":"Sun","length":180000,"artist-credit":[{"name":"Blue"}],"releases":[{"id":"first","title":"Sky","media":[{"position":1,"track":[{"number":"1","id":"one"}]},{"position":2,"track":[{"number":"4","id":"two"}]}]}]}]}`)
	})
	q := Query{Title: "Sun", Artist: "Blue", Album: "Sky", Millis: 180000}
	list, e := c.brainz(t.Context(), q)
	if e != nil || len(list) != 2 {
		t.Fatal(e, list)
	}
	Rank(q, list)
	if _, reason := Automatic(list[:1], 96, false); reason == "" {
		t.Fatal("automatic selection of ambiguous track")
	}
	clear(c.last)
	q.IDs.Track = "two"
	list, e = c.brainz(t.Context(), q)
	if e != nil || len(list) != 1 || list[0].Tags.First("DISCNUMBER") != "2" || list[0].Tags.First("TRACKNUMBER") != "4" {
		t.Fatal(e, list)
	}
	Rank(q, list)
	if _, reason := Automatic(list, 96, false); reason != "" {
		t.Fatal(reason)
	}
}
func TestReleasePinBeforeDisplayLimit(t *testing.T) {
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf(`{"id":"old%d","title":"Sky"}`, i))
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		return jsonReply(200, `{"recordings":[{"id":"other","title":"Sun","length":180000,"artist-credit":[{"name":"Blue"}],"releases":[`+strings.Join(many, ",")+`]},{"id":"wanted","title":"Sun","length":180000,"artist-credit":[{"name":"Blue"}],"releases":[{"id":"new","title":"Sky"}]}]}`)
	})
	q := Query{Title: "Sun", Artist: "Blue", Album: "Sky", Millis: 180000, IDs: EditionIDs{Release: "new"}}
	items, err := c.brainz(t.Context(), q)
	if err != nil || len(items) != 36 || items[0].IDs.Release != "new" {
		t.Fatal(err, len(items))
	}
	Rank(q, items)
	if len(Group(items)) != 36 {
		t.Fatal("edition choices collapsed")
	}
}

func TestDiscogsRequiresTokenForID(t *testing.T) {
	t.Setenv("MEIKOTAG_DISCOGS_TOKEN", "")
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unexpected unauthenticated query")
		return nil, nil
	})
	link := "https://www.discogs.com/zh/release/123-Test"
	if AlbumProvider(ITunes, link) != Discogs {
		t.Fatal("hidden token field")
	}
	if _, err := c.Albums(t.Context(), ITunes, link, ""); err == nil {
		t.Fatal("no token")
	}
}
