package uiapp

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

// Pending entries live only as long as their visible row. The UI thread
// owns the queue, one wakeup serves a burst, and only two reads can run.
// Active-track artwork is independent of this queue.
type thumbnailRequest struct {
	key    artKey
	ready  time.Time
	dst    *ui.Signal[*ui.Bitmap]
	cancel context.CancelFunc
}

func (c *artCache) enqueue(key artKey, dst *ui.Signal[*ui.Bitmap]) func() {
	req := &thumbnailRequest{key: key, dst: dst, ready: time.Now().Add(50 * time.Millisecond)}
	c.pending = append(c.pending, req)
	c.dispatch()
	return func() {
		if req.cancel != nil {
			req.cancel()
		} else if i := slices.Index(c.pending, req); i >= 0 {
			c.pending = slices.Delete(c.pending, i, i+1)
		}
	}
}

func (c *artCache) dispatch() {
	if c.waiting || c.a.ctx.Err() != nil {
		return
	}
	for c.running < 2 && len(c.pending) > 0 {
		req := c.pending[0]
		if delay := time.Until(req.ready); delay > 0 {
			c.waiting = true
			time.AfterFunc(delay, func() {
				if c.a.ctx.Err() == nil {
					c.a.c.Post(func() { c.waiting = false; c.dispatch() })
				}
			})
			return
		}
		c.pending = slices.Delete(c.pending, 0, 1)
		if img, ok := c.lookup(req.key); ok {
			req.dst.Set(img)
			continue
		}
		ctx, cancel := context.WithCancel(c.a.ctx)
		req.cancel = cancel
		c.running++
		go c.loadThumbnail(ctx, req)
	}
}

func (c *artCache) loadThumbnail(ctx context.Context, req *thumbnailRequest) {
	var img *ui.Bitmap
	var err error
	if ctx.Err() == nil {
		var data []byte
		data, err = media.ReadCover(req.key.path)
		if err == nil {
			img = c.small.decode(ctx, data, thumbEdge, thumbEntries)
		}
	}
	c.a.c.Post(func() {
		c.running--
		if err == nil && ctx.Err() == nil {
			c.remember(req.key, img)
			req.dst.Set(img)
		}
		req.cancel()
		c.dispatch()
	})
}
