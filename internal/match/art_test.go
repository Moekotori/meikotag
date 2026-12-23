package match

import (
	"net/http"
	"testing"
)

func TestReleaseArtworkTypes(t *testing.T) {
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "coverartarchive.org" || r.Header.Get("Authorization") != "" {
			t.Error(r.URL)
		}
		return jsonReply(200, `{"images":[{"front":true,"image":"http://archive.org/f.jpg","thumbnails":{"1200":"https://ia.archive.org/1200.jpg"}},{"back":true,"image":"https://archive.org/b.jpg"},{"types":["Booklet"],"image":"https://archive.org/c.jpg"},{"types":["Medium"],"image":"https://archive.org/d.jpg"},{"image":"https://evilarchive.org/e.jpg"},{"image":"https://e.test@archive.org/f.jpg"},{"image":"https://archive.org/b.jpg"}]}`)
	})
	entries, err := c.ReleaseArt(t.Context(), Album{Source: MusicBrainz, ID: "11111111-2222-3333-4444-555555555555"})
	if err != nil || len(entries) != 5 || entries[0].Album().ArtURL != "https://archive.org/f.jpg" {
		t.Fatal(entries, err)
	}
	for i, want := range []byte{3, 3, 4, 5, 6} {
		if entries[i].Kind != want {
			t.Fatal(entries[i])
		}
	}
}
