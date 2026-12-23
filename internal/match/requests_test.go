package match

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"meikotag/internal/media"
)

func tinyArtwork(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestRequestSlotsAndPacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient()
		var started atomic.Int32
		release := make(chan struct{})
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			started.Add(1)
			<-release
			return jsonReply(200, "abc")
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var wg sync.WaitGroup
		for i := range maxRequests + 2 {
			wg.Go(func() {
				_, _ = c.get(ctx, fmt.Sprintf("https://img%d.mzstatic.com/art", i), 8)
			})
		}
		synctest.Wait()
		if started.Load() != maxRequests {
			t.Errorf("opened %d requests, cap %d", started.Load(), maxRequests)
		}
		cancel()
		close(release)
		wg.Wait()
		if len(c.slots) != 0 || len(c.pending) != 0 || started.Load() != maxRequests {
			t.Fatal("leaked slots or started a queued request after cancellation")
		}

		var times []time.Time
		var mu sync.Mutex
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			times = append(times, time.Now())
			mu.Unlock()
			return jsonReply(200, "ok")
		})
		for i := range 4 {
			wg.Go(func() {
				if _, err := c.get(t.Context(), fmt.Sprintf("https://musicbrainz.org/%d", i), 8); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if len(times) != 4 {
			t.Fatal(times)
		}
		for i := 1; i < len(times); i++ {
			if times[i].Sub(times[i-1]) < 1100*time.Millisecond {
				t.Fatal("requests started too close together", times)
			}
		}
	})
}

func TestPacingHonorsExtendedDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient()
		const host = "lrclib.net"
		if err := c.wait(t.Context(), host); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- c.wait(t.Context(), host) }()
		synctest.Wait()
		c.mu.Lock()
		deadline := time.Now().Add(3 * time.Second)
		c.last[host] = deadline
		c.mu.Unlock()
		if err := <-done; err != nil || time.Now().Before(deadline) {
			t.Fatal("started a queued request during Retry-After", err)
		}
	})
}

func TestSharedReadCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewClient()
		const url = "https://lrclib.net/api/search?track_name=wave"
		var starts atomic.Int32
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			if starts.Add(1) == 1 {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return jsonReply(200, "ok")
		})
		leader, stop := context.WithCancel(t.Context())
		defer stop()
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := c.get(leader, url, 64); !errors.Is(err, context.Canceled) {
				t.Error("leader", err)
			}
		})
		synctest.Wait()
		waiter, leave := context.WithCancel(t.Context())
		defer leave()
		wg.Go(func() {
			if _, err := c.get(waiter, url, 64); !errors.Is(err, context.Canceled) {
				t.Error("waiter", err)
			}
		})
		for range 5 {
			wg.Go(func() {
				b, err := c.get(t.Context(), url, 64)
				if err != nil || string(b) != "ok" {
					t.Error("surviving request", err)
				}
			})
		}
		synctest.Wait()
		leave()
		synctest.Wait()
		stop()
		wg.Wait()
		if starts.Load() != 2 || len(c.pending) != 0 {
			t.Fatal("expected one shared retry", starts.Load())
		}
	})
}

func TestLyricsAndArtworkOverlap(t *testing.T) {
	art := tinyArtwork(t)
	synctest.Test(t, func(t *testing.T) {
		c := NewClient()
		var covers atomic.Int32
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			time.Sleep(80 * time.Millisecond)
			switch r.URL.Host {
			case "c.y.qq.com":
				return jsonReply(200, `{"code":0,"lyric":"hello","trans":"你好"}`)
			case "raw.githubusercontent.com":
				return jsonReply(200, `<tt><body><div><p begin="1s"><span>Hi</span></p></div></body></tt>`)
			case "y.gtimg.cn":
				covers.Add(1)
				return jsonReply(200, art)
			}
			t.Errorf("unexpected host %s", r.URL.Host)
			return jsonReply(404, "")
		})
		x := newCandidate(QQ, "aaa", "Ocean", "Sky", "Tide", 90000)
		x.ArtURL, x.NumericID = "https://y.gtimg.cn/cover.png", "123"
		start := time.Now()
		d := c.ResolveWith(t.Context(), x, All, Options{AMLL: true})
		if time.Since(start) != 80*time.Millisecond || d.Candidate.Lyrics != "hello" ||
			d.Candidate.Translation != "你好" || d.WordSource != AMLL || string(d.Cover) != art || len(d.Problems) > 0 {
			t.Fatalf("elapsed %s, result %+v", time.Since(start), d)
		}
		if next := c.Resolve(t.Context(), x, OnlyCover); len(next.Cover) == 0 || covers.Load() != 1 {
			t.Fatal("did not reuse album art")
		}
		x.ArtURL += "?second"
		without := c.ResolveWith(t.Context(), x, TagsAndCover, Options{SkipCover: true})
		if len(without.Cover) != 0 || covers.Load() != 1 || without.Candidate.Title != "Ocean" {
			t.Fatal("downloaded an unneeded cover")
		}
	})
}

func TestRoutedDetailsShared(t *testing.T) {
	art := tinyArtwork(t)
	synctest.Test(t, func(t *testing.T) {
		c := NewClient()
		var details atomic.Int32
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			time.Sleep(40 * time.Millisecond)
			switch r.URL.Path {
			case "/api/song/detail/":
				details.Add(1)
				return jsonReply(200, `{"songs":[{"no":4,"album":{"picUrl":"https://p1.music.126.net/cover"}}]}`)
			case "/api/song/lyric":
				return jsonReply(200, `{"code":200,"lrc":{"lyric":"[00:01]Wave"}}`)
			case "/cover":
				return jsonReply(200, art)
			}
			t.Errorf("unexpected URL %s", r.URL)
			return jsonReply(404, "")
		})
		q := Query{Title: "Ocean", Artist: "Sky", Album: "Tide", Millis: 90000}
		items := []Candidate{newCandidate(NetEase, "27", q.Title, q.Artist, q.Album, q.Millis)}
		Rank(q, items)
		opt := Options{Routes: Routes{Tags: NetEase, Lyrics: NetEase, Cover: NetEase}}
		start := time.Now()
		p, note, err := c.RoutedPatch(t.Context(), media.Record{}, Result{List: items}, All, opt, 96, false)
		t.Logf("simulated latency %v, detail requests %d", time.Since(start), details.Load())
		if err != nil || p.Tags.First("TRACKNUMBER") != "4" || p.Tags.First("LYRICS") != "[00:01]Wave" ||
			string(p.Cover) != art || !strings.HasPrefix(note, "标签 ") || !strings.Contains(note, " · 歌词 ") ||
			!strings.Contains(note, " · 封面 ") || items[0].Tags.First("TRACKNUMBER") != "" {
			t.Fatal("incomplete or mixed fields", p, note, err)
		}
		if details.Load() != 1 || time.Since(start) > 380*time.Millisecond {
			t.Fatal("duplicate metadata request or serial route")
		}
	})
}
