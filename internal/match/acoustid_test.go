package match

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestFingerprintPrivacyAndReleases(t *testing.T) {
	const rec = "11111111-2222-3333-4444-555555555555"
	const id = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	c := NewClient()
	calls := 0
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host == "musicbrainz.org" {
			if r.URL.Query().Get("recording") != rec || r.Header.Get("Authorization") != "" || strings.Contains(r.URL.String(), "secret") {
				t.Error(r.URL)
			}
			return jsonReply(200, `{"release-count":2,"releases":[{"id":"`+id+`","title":"Suite","country":"JP"}]}`)
		}
		if r.Method != "POST" || r.URL.String() != "https://api.acoustid.org/v2/lookup" || r.ParseForm() != nil || r.PostForm.Get("duration") != "221" || r.PostForm.Get("fingerprint") != "abcde12-9_" || r.PostForm.Get("client") != "secret" || len(r.PostForm) != 5 {
			t.Error("lookup data")
		}
		return jsonReply(200, `{"status":"ok","results":[{"score":0.2,"recordings":[{"id":"`+rec+`","title":"Low"}]},{"id":"`+id+`","score":0.96,"recordings":[{"id":"`+rec+`","title":"Hit","duration":222,"artists":[{"name":"Singer"}]}]}]}`)
	})
	h, e := c.FingerprintLookup(t.Context(), "secret", "abcde12-9_", 221)
	if e != nil || len(h) != 1 || h[0].Title != "Hit" || h[0].Tags.First("ACOUSTID_ID") != id || h[0].Tags.First("MUSICBRAINZ_TRACKID") != rec || len(c.bodies) != 0 {
		t.Fatal(h, e)
	}
	list, n, e := c.RecordingReleases(t.Context(), rec, 0)
	if e != nil || len(list) != 1 || list[0].ID != id || n != 1 {
		t.Fatal(list, n, e)
	}
	if _, err := c.FingerprintLookup(t.Context(), "secret", "bad\npost", 221); err == nil {
		t.Fatal("bad data accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.FingerprintLookup(ctx, "secret", "abcde12-9_", 221); !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal(err, calls)
	}
}
