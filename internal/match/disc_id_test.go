package match

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestDiscID(t *testing.T) {
	// MusicBrainz API discid example
	toc := TOC{[]int{150, 22767, 41887, 58317, 72102, 91375, 104652, 115380, 132165, 143932, 159870, 174597}, 267257}
	if got := toc.DiscID(); got != "I5l9cCSFccLKFEKS.7wqSZAorPU-" {
		t.Fatal(got)
	}
	if (TOC{[]int{150, 150}, 329}).DiscID() != "" {
		t.Fatal("repeated offset")
	}
	toc = TOC{[]int{150}, 3917}
	id := toc.DiscID()
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		// The discid resource does not accept inc=discids without the
		// explicit releases include. Only the later release lookup needs it.
		if r.URL.Path != "/ws/2/discid/"+id || strings.Contains(r.URL.RawQuery, "toc=") || strings.Contains(r.URL.Query().Get("inc"), "discids") {
			t.Fatal(r.URL)
		}
		return jsonReply(200, fmt.Sprintf(`{"id":%q,"releases":[{"id":"00000000-1111-2222-3333-444444444444","title":"Release"}]}`, id))
	})
	albums, e := c.DiscAlbums(t.Context(), toc)
	if e != nil || len(albums) != 1 || albums[0].discID != id {
		t.Fatal(albums, e)
	}
	a := albums[0]
	var r mbRelease
	body := fmt.Sprintf(`{"id":%q,"track-count":2,"media":[{"position":1,"discs":[{"id":"different"}],"tracks":[{"title":"Disc 1","position":1}]},{"position":2,"discs":[{"id":%q}],"tracks":[{"title":"Disc 2","position":1}]}]}`, a.ID, id)
	if e = json.Unmarshal([]byte(body), &r); e != nil {
		t.Fatal(e)
	}
	a.brainz = &r
	tracks, e := c.releaseTracks(t.Context(), a)
	if e != nil || len(tracks) != 1 || tracks[0].Title != "Disc 2" || tracks[0].Tags.First("MUSICBRAINZ_DISCID") != id {
		t.Fatal(tracks, e)
	}
	r.Media[0].Discs[0].ID = id
	if _, e = c.releaseTracks(t.Context(), a); e == nil {
		t.Fatal("ambiguous medium")
	}
}
