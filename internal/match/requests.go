package match

import (
	"context"
	"strings"
	"time"

	"meikotag/internal/media"
)

const maxRequests = 16

type hostLane struct {
	token chan struct{}
	users int
}

func requestInterval(host string) time.Duration {
	switch host {
	case "api.deezer.com":
		return 265 * time.Millisecond
	case "api.discogs.com":
		return 2500 * time.Millisecond
	case "api.acoustid.org":
		return 400 * time.Millisecond
	case "musicbrainz.org":
		return 1100 * time.Millisecond
	case "itunes.apple.com":
		return 3100 * time.Millisecond
	case "music.163.com":
		return 300 * time.Millisecond
	default:
		return 180 * time.Millisecond
	}
}

// Only the head request on a host runs a timer. Never occupy an HTTP slot
// while waiting for a provider's next start time.
func (c *Client) wait(ctx context.Context, host string) error {
	c.mu.Lock()
	lane := c.lanes[host]
	if lane == nil {
		// Cover CDNs can return many distinct subdomains over a long run.
		if len(c.lanes) >= 64 {
			for name, v := range c.lanes {
				if v.users == 0 && time.Since(c.last[name]) >= requestInterval(name) {
					delete(c.lanes, name)
					delete(c.last, name)
				}
			}
		}
		lane = &hostLane{token: make(chan struct{}, 1)}
		c.lanes[host] = lane
	}
	lane.users++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		lane.users--
		c.mu.Unlock()
	}()
	select {
	case lane.token <- struct{}{}:
		defer func() { <-lane.token }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// Another in-flight request may receive Retry-After while the head
	// of this lane sleeps. Honor the extended deadline before proceeding.
	for {
		c.mu.Lock()
		delay := requestInterval(host) - time.Since(c.last[host])
		if delay <= 0 {
			c.last[host] = time.Now()
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

type bodyEntry struct {
	expires time.Time
	body    []byte
}

type requestKey struct {
	url   string
	limit int64
}

type pendingRead struct {
	done     chan struct{}
	body     []byte
	err      error
	canceled bool
}

// All internal decoders treat response bytes as immutable. Identical requests
// share one read, including its place in the host queue. A canceled leader
// cannot poison another live search for that recording.
func (c *Client) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	key := requestKey{path, limit}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		if entry, ok := c.bodies[key]; ok && time.Now().Before(entry.expires) {
			c.mu.Unlock()
			return entry.body, nil
		}
		call := c.pending[key]
		if call == nil {
			call = &pendingRead{done: make(chan struct{})}
			c.pending[key] = call
			c.mu.Unlock()
			call.body, call.err = c.fetch(ctx, path, limit)
			call.canceled = call.err != nil && ctx.Err() != nil
			c.mu.Lock()
			// The search result cache already holds parsed queries. Only retain
			// small detail replies and artwork, with an aggregate bound.
			if call.err == nil && len(call.body) > 0 && len(call.body) <= 1<<20 && (strings.Contains(path, "/api/song/")) {
				if old, ok := c.bodies[key]; ok {
					c.bodyBytes -= len(old.body)
					delete(c.bodies, key)
				}
				for len(c.bodies) >= 48 || c.bodyBytes+len(call.body) > 3<<20 {
					var oldest requestKey
					var at time.Time
					for k, v := range c.bodies {
						if at.IsZero() || v.expires.Before(at) {
							oldest, at = k, v.expires
						}
					}
					c.bodyBytes -= len(c.bodies[oldest].body)
					delete(c.bodies, oldest)
				}
				c.bodies[key] = bodyEntry{time.Now().Add(5 * time.Minute), call.body}
				c.bodyBytes += len(call.body)
			}
			delete(c.pending, key)
			close(call.done)
			c.mu.Unlock()
			return call.body, call.err
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-call.done:
			if !call.canceled {
				return call.body, call.err
			}
		}
	}
}

type coverEntry struct {
	url   string
	data  []byte
	until time.Time
}

// Keep a few recently verified album covers. Large images are still shared
// by overlapping downloads, but must not stay resident between jobs.
func (c *Client) cover(ctx context.Context, path string) ([]byte, error) {
	const maxBytes = 4 << 20
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	for _, v := range c.covers {
		if v.url == path && time.Now().Before(v.until) {
			c.mu.Unlock()
			return v.data, nil
		}
	}
	c.mu.Unlock()
	b, err := c.get(ctx, path, media.MaxCover)
	if err != nil {
		return nil, err
	}
	if _, err := media.CheckCover(b); err != nil {
		return nil, err
	}
	if cap(b) <= maxBytes {
		c.mu.Lock()
		now := time.Now()
		keep := []coverEntry{{path, b, now.Add(5 * time.Minute)}}
		size := cap(b)
		for _, v := range c.covers {
			if v.url != path && now.Before(v.until) && len(keep) < 4 && size+cap(v.data) <= maxBytes {
				keep = append(keep, v)
				size += cap(v.data)
			}
		}
		c.covers = keep
		c.mu.Unlock()
	}
	return b, nil
}
