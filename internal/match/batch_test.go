package match

import (
	"io"
	"meikotag/internal/media"
	"net/http"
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
	if sameRecording(list[0], list[1], 96) {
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
