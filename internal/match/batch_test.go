package match

import (
	"context"
	"io"
	"meikotag/internal/media"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEditionOnAlbumAndMissingFirst(t *testing.T) {
	q := Query{Title: "Song", Artist: "Artist", Millis: 211000}
	for _, title := range []string{"Live at Tokyo Dome", "REMIX", "伴奏", "Acoustic", "2026 Remastered", "现场版"} {
		v := q
		v.Album = title
		if e := Compare(q, v); e.Total >= 90 || e.Warning == "" || e.Version == "" {
			t.Fatal(title, e)
		}
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/song/lyric" {
			t.Errorf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":200,"uncollected":true}`))}, nil
	})
	list := []Candidate{{Source: NetEase, ID: "1", Query: q}, {Source: LRCLib, ID: "2", Query: q, Lyrics: "synced"}}
	Rank(q, list)
	if list[0].Source != NetEase {
		t.Fatal("setup")
	}
	local := media.Record{Tags: media.Tags{"LYRICS:TRANSLATION": {"keep"}}}
	d, block := c.ResolveBatch(t.Context(), list, OnlyLyrics, 96, local, true)
	patch := d.ForTrack(OnlyLyrics, local, true)
	if block != "" || d.Candidate.Source != LRCLib || patch.Tags.First("LYRICS") != "synced" || len(patch.Tags) != 1 {
		t.Fatal(block, d, patch)
	}
	list[1].Millis += 3000
	if fallbackRecording(list[0], list[1], 96) {
		t.Fatal("fallback crossed version boundary")
	}
	list[1].Millis -= 3000
	list[1].Album = "Live at Tokyo Dome"
	Rank(q, list)
	d, block = c.ResolveBatch(t.Context(), list, OnlyLyrics, 96, local, true)
	if d.Candidate.Lyrics != "" || block != "" {
		t.Fatal("untrusted recording", d, block)
	}
}
func TestCoalesceRequests(t *testing.T) {
	c := NewClient()
	var count atomic.Int32
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		time.Sleep(8 * time.Millisecond)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			b, e := c.get(t.Context(), "https://music.163.com/api/song/lyric?id=1", 100)
			if e != nil || string(b) != "ok" {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
}
func TestBatchDetailsUseReturnedID(t *testing.T) {
	c := NewClient()
	var requests atomic.Int32
	c.http.Transport = mockTransport(func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		if n := strings.Count(req.URL.Query().Get("ids"), ","); n != 2 {
			t.Error("expected three distinct ids", n)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":200,"songs":[{"id":33,"no":3},{"id":11,"no":1}]}`))}, nil
	})
	ctx := BatchContext(t.Context())
	var g sync.WaitGroup
	for _, id := range []int{11, 22, 33, 11} {
		g.Go(func() {
			v, err := c.songDetail(ctx, strconv.Itoa(id))
			if id == 22 {
				if err == nil {
					t.Error("missing result inherited another song")
				}
				return
			}
			if err != nil || v.No != id/11 {
				t.Error(id, v, err)
			}
		})
	}
	g.Wait()
	if requests.Load() != 1 {
		t.Error("requests", requests.Load())
	}
	if _, err := c.songDetail(ctx, "33"); err != nil || requests.Load() != 1 {
		t.Error("cache", err)
	}
}
func TestDeferredLyricsOnlyOnMiss(t *testing.T) {
	c := NewClient()
	var other atomic.Int32
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		var payload string
		switch r.URL.Path {
		case "/api/search/get/web":
			payload = `{"code":200,"result":{"songs":[{"id":1,"name":"Song","album":{"name":"Album"},"artists":[{"name":"Who"}],"duration":150000}]}}`
		case "/api/song/lyric":
			payload = `{"code":200,"uncollected":true}`
		case "/api/search":
			other.Add(1)
			payload = `[{"id":3,"trackName":"Song","artistName":"Who","albumName":"Album","duration":150,"syncedLyrics":"[00:00.01]ok"}]`
		default:
			t.Error("outside requested scope", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	q := Query{Title: "Song", Artist: "Who", Album: "Album", Millis: 150000}
	r := c.SearchBatch(t.Context(), q, OnlyLyrics, 96)
	if other.Load() != 0 || len(r.List) != 1 {
		t.Fatal(r)
	}
	c.mu.Lock()
	clear(c.last)
	c.mu.Unlock()
	d, reason := c.ResolveBatch(t.Context(), r.List, OnlyLyrics, 96, media.Record{}, true)
	if other.Load() != 1 || reason != "" || d.Candidate.Source != LRCLib || len(d.Problems) != 0 {
		t.Fatal(d, reason)
	}
}

// Optional real, public metadata checks. The default suite is offline.
func TestNetworkSmoke(t *testing.T) {
	if os.Getenv("MEIKOTAG_NETWORK") != "1" {
		t.Skip("network test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
	defer cancel()
	c := NewClient()
	q := Query{Title: "Shape of You", Artist: "Ed Sheeran", Millis: 233713}
	start := time.Now()
	results := c.Search(ctx, q, OnlyLyrics, nil)
	t.Logf("search %d sources, %d candidates, %s, %v", results.Finished, len(results.List), time.Since(start), results.Problems)
	if len(results.List) == 0 {
		t.Fatal("no network results")
	}
	for _, v := range results.List {
		if v.Source != NetEase || v.Score.Total != 100 || v.Album == "" {
			continue
		}
		q.Album = v.Album
		c = NewClient()
		start = time.Now()
		r := c.SearchBatch(ctx, q, OnlyLyrics, 96)
		resolved, reason := c.ResolveBatch(ctx, r.List, OnlyLyrics, 96, media.Record{}, true)
		t.Logf("batch %d primary sources, %s, %s, score %d, main lyric available %t, blocked %s, %v", r.Finished, time.Since(start), resolved.SourceLabel(), resolved.Candidate.Score.Total, resolved.Candidate.Lyrics != "", reason, resolved.Problems)
		return
	}
}
