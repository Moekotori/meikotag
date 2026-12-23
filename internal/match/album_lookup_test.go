package match

import (
	"net/http"
	"strings"
	"testing"
)

func TestReleaseQueriesAndClassical(t *testing.T) {
	const id = "11111111-2222-3333-4444-555555555555"
	for _, text := range []string{"https://musicbrainz.org/release-group/" + id, "https://x.org/release/" + id, "https://musicbrainz.org@x.org/release/" + id, "barcode:test", "https://discogs.com/master/12"} {
		if _, e := parseLookup(MusicBrainz, text); e == nil {
			t.Fatal("bad lookup", text)
		}
	}
	for _, key := range []string{"catno:ABC-123", "barcode:4901234567890"} {
		c := NewClient()
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			pre, value, _ := strings.Cut(key, ":")
			if r.URL.Query().Get("query") != pre+":\""+value+"\"" {
				t.Error(r.URL)
			}
			return jsonReply(200, `{"releases":[{"id":"`+id+`","title":"Test","label-info":[{"catalog-number":"ABC-123","label":{"name":"Sea"}}]}]}`)
		})
		found, e := c.Albums(t.Context(), MusicBrainz, key, "")
		if e != nil || len(found) != 1 || found[0].Catalog != "ABC-123" {
			t.Fatal(found, e)
		}
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/ws/2/release/"+id {
			t.Errorf("%v", r.URL)
		}
		return jsonReply(200, `{"id":"`+id+`","title":"Suite","barcode":"12345678","release-group":{"id":"group"},"media":[{"position":1,"format":"CD","tracks":[{"id":"track","position":1,"recording":{"title":"I","id":"rec","relations":[{"type":"instrument","attributes":["violin"],"artist":{"name":"Player"}},{"type":"performance","work":{"id":"work","title":"Allegro","relations":[{"type":"parts","direction":"backward","ordering-key":2,"work":{"title":"Suite","id":"parent"}},{"type":"composer","artist":{"name":"Writer"}}]}}]}}]}]}`)
	})
	albums, e := c.Albums(t.Context(), ITunes, "https://musicbrainz.org/release/"+id, "")
	if e != nil || len(albums) != 1 {
		t.Fatal(e)
	}
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("reloaded direct release", r.URL)
		return nil, nil
	})
	tracks, e := c.AlbumTracks(t.Context(), albums[0])
	if e != nil || len(tracks) != 1 {
		t.Fatal(e)
	}
	for k, v := range map[string]string{"WORK": "Suite", "MOVEMENT": "Allegro", "MOVEMENTNUMBER": "2", "PERFORMER:VIOLIN": "Player", "COMPOSER": "Writer", "MUSICBRAINZ_RELEASETRACKID": "track", "MUSICBRAINZ_TRACKID": "rec", "MUSICBRAINZ_RELEASEGROUPID": "group", "BARCODE": "12345678"} {
		if tracks[0].Tags.First(k) != v {
			t.Fatal(k, tracks)
		}
	}
}
func TestDiscogsLookup(t *testing.T) {
	c := NewClient()
	ctx := WithDiscogsToken(t.Context(), "test-key")
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Discogs token=test-key" || r.URL.Host != "api.discogs.com" || strings.Contains(r.URL.String(), "test-key") {
			t.Error("authorization or host")
		}
		if r.URL.Path == "/database/search" {
			if r.URL.Query().Get("catno") != "AB 12" {
				t.Error(r.URL)
			}
			return jsonReply(200, `{"results":[{"id":123,"title":"A - B","catno":"AB 12"}]}`)
		}
		return jsonReply(200, `{"id":123,"title":"B","artists":[{"name":"A"}],"tracklist":[{"type_":"heading","title":"skip"},{"position":"1-1","duration":"3:02","title":"Song"},{"type_":"index","title":"Suite","sub_tracks":[{"position":"2-1","title":"Presto"}]}]}`)
	})
	albums, e := c.Albums(ctx, Discogs, "目录号:AB 12", "")
	if e != nil || len(albums) != 1 || albums[0].ID != "123" {
		t.Fatal(e, albums)
	}
	clear(c.last)
	v, e := c.AlbumTracks(ctx, albums[0])
	if e != nil || len(v) != 2 || v[0].Millis != 182000 || v[1].Tags.First("WORK") != "Suite" || v[1].Tags.First("DISCNUMBER") != "2" || v[0].Tags.First("DISCOGS_RELEASE_ID") != "123" {
		t.Fatal(v, e)
	}
}
