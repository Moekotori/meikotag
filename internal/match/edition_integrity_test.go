package match

import (
	"encoding/json"
	"fmt"
	"meikotag/internal/media"
	"net/http"
	"strings"
	"testing"
)

func TestEditionIncompleteAlbum(t *testing.T) {
	for _, n := range []int{2, 200} {
		c := NewClient()
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			entries := []string{fmt.Sprintf(`{"collectionId":2,"wrapperType":"collection","trackCount":%d}`, n+1)}
			for i := 1; i <= n; i++ {
				entries = append(entries, fmt.Sprintf(`{"collectionId":2,"kind":"song","trackId":%d,"trackName":"test"}`, i))
			}
			entries = append(entries, `{"collectionId":2,"kind":"music-video","trackId":999,"trackName":"video"}`)
			return jsonReply(200, `{"results":[`+strings.Join(entries, ",")+`]}`)
		})
		if _, e := c.AlbumTracks(t.Context(), Album{Source: ITunes, ID: "2"}); e == nil || !strings.Contains(e.Error(), fmt.Sprintf("取得 %d 首，声明 %d 首", n, n+1)) {
			t.Fatal(e)
		}
	}
}

func TestEditionIntegrity(t *testing.T) {
	for _, ids := range [][]string{{"A", "B"}, {"B", "A"}} {
		if uniqueISRC(ids, "") != "" || uniqueISRC(ids, "B") != "B" {
			t.Fatal(ids)
		}
	}
	for _, group := range []string{"other", "", "local"} {
		c := NewClient()
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			return jsonReply(200, `{"recordings":[{"id":"rec","title":"One","releases":[{"id":"rel","title":"Album","release-group":{"id":"`+group+`"}}]}]}`)
		})
		q := Query{Title: "One", Album: "Album", IDs: EditionIDs{Group: "local"}}
		v, e := c.brainz(t.Context(), q)
		if e != nil || len(v) != 1 || v[0].Tags.First("MUSICBRAINZ_RELEASEGROUPID") != group {
			t.Fatal(e, v)
		}
		if score := prepare(q).assess(v[0]); score.Conflict(false) == "" {
			t.Fatal("automatic match from group only", group)
		}
		if group != "" && group != "local" && q.IDs.Conflict(v[0].Edition(), false) == "" {
			t.Fatal("group conflict")
		}
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		return jsonReply(200, `{"results":[{"collectionId":2,"trackName":"One","trackId":1},{"collectionId":2,"trackName":"One","trackId":1}]}`)
	})
	if _, e := c.AlbumTracks(t.Context(), Album{Source: ITunes, ID: "2", Count: 3}); e == nil || !strings.Contains(e.Error(), "取得 1 首，声明 3 首") {
		t.Fatal(e)
	}
	var rel []mbRelation
	e := json.Unmarshal([]byte(`[{"type":"performance","work":{"title":"a","id":"1","relations":[{"type":"parts","ordering-key":1,"direction":"backward","work":{"title":"A","id":"x"}}]}},{"type":"performance","work":{"title":"b","id":"2","relations":[{"type":"parts","ordering-key":2,"direction":"backward","work":{"title":"B","id":"y"}}]}}]`), &rel)
	tags := media.Tags{}
	parts := addWorks(tags, rel)
	if e != nil || len(parts) != 2 || tags.First("MOVEMENT") != "" || parts[0].First("MOVEMENT") != "a" || parts[1].First("MUSICBRAINZ_PARENTWORKID") != "y" {
		t.Fatal(e, tags, parts)
	}
}
