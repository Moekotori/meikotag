package match

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Share the actual HTTP request across workers (duplicate tracks, album
// artwork), but keep per-query scoring and per-file edits independent.
type request struct {
	ready chan struct{}
	body  []byte
	err   error
}
type bodyEntry struct {
	expires time.Time
	body    []byte
}

func (c *Client) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	key := strconv.FormatInt(limit, 10) + " " + path
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		if entry, ok := c.bodies[key]; ok && time.Now().Before(entry.expires) {
			c.mu.Unlock()
			return entry.body, nil
		}
		if existing := c.flights[key]; existing != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-existing.ready:
				if errors.Is(existing.err, context.Canceled) || errors.Is(existing.err, context.DeadlineExceeded) {
					continue
				}
				return existing.body, existing.err
			}
		}
		current := &request{ready: make(chan struct{})}
		c.flights[key] = current
		c.mu.Unlock()
		current.body, current.err = c.fetch(ctx, path, limit)
		c.mu.Lock()
		// The search result cache already holds parsed queries. Only retain
		// small detail replies and artwork, with an aggregate bound.
		if current.err == nil && len(current.body) > 0 && len(current.body) <= 1<<20 && (strings.Contains(path, "/api/song/") || limit > 5<<20) {
			if old, ok := c.bodies[key]; ok {
				c.bodyBytes -= len(old.body)
				delete(c.bodies, key)
			}
			for len(c.bodies) >= 48 || c.bodyBytes+len(current.body) > 3<<20 {
				var oldest string
				var at time.Time
				for k, v := range c.bodies {
					if at.IsZero() || v.expires.Before(at) {
						oldest, at = k, v.expires
					}
				}
				c.bodyBytes -= len(c.bodies[oldest].body)
				delete(c.bodies, oldest)
			}
			c.bodies[key] = bodyEntry{time.Now().Add(5 * time.Minute), current.body}
			c.bodyBytes += len(current.body)
		}
		delete(c.flights, key)
		close(current.ready)
		c.mu.Unlock()
		return current.body, current.err
	}
}
