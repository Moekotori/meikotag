package match

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

// Warm the provider cache to isolate candidate scoring, merging and sorting
// from network delays. Never let a benchmark send any external traffic.
func catalogFixture(t testing.TB) (*Client, Query) {
	t.Helper()
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected HTTP request %s", r.URL)
		return jsonReply(400, "")
	})
	q := Query{Title: "海と風", Artist: "Sky", Album: "Wave", Millis: 180000}
	for _, source := range []string{NetEase, LRCLib, MusicBrainz, ITunes, QQ} {
		_, err := c.lookup(t.Context(), source, q, func(context.Context, Query) ([]Candidate, error) {
			var list []Candidate
			for i := range 12 {
				id := fmt.Sprint(i + 1)
				x := newCandidate(source, id, q.Title, q.Artist, q.Album, q.Millis+int64(i)*3000)
				if source == LRCLib {
					x.Lyrics = "[00:01.00]Wave"
				}
				list = append(list, x)
			}
			return list, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return c, q
}

func TestSearchScoresBelongToTrack(t *testing.T) {
	c, q := catalogFixture(t)
	for _, duration := range []int64{180000, 210000, 183000} {
		q.Millis = duration
		check := func(result Result) {
			for i, x := range result.List {
				if x.Score != Compare(q, x.Query) || i > 0 && result.List[i-1].Score.Total < x.Score.Total {
					t.Fatal("wrong score or order", i, x)
				}
			}
		}
		v := c.SearchWith(t.Context(), q, All, Options{QQ: true}, nil, check)
		check(v)
		if len(v.List) != 60 || v.List[0].Millis != duration {
			t.Fatal("stale score from previous track", duration)
		}
	}
}

func BenchmarkCachedSearch(b *testing.B) {
	c, q := catalogFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		v := c.SearchWith(b.Context(), q, All, Options{QQ: true}, nil, nil)
		if len(v.List) != 60 || v.List[0].Millis != q.Millis {
			b.Fatal("incorrect candidates")
		}
	}
}
