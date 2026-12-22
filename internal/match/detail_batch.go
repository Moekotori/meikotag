package match

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

type songDetail struct {
	ID    int64
	No    int
	Disc  string
	Album struct {
		PicURL, Company string
		Artist          struct{ Name string }
	}
}
type detailReply struct {
	done chan struct{}
	song songDetail
	err  error
}
type detailBatch struct {
	ctx     context.Context
	mu      sync.Mutex
	waiting []string
	results map[string]*detailReply
	recent  []string
}
type detailKey struct{}

// BatchContext is scoped to one job, including its cancel signal. Queued
// callers keep independent lyric, artwork and audio write operations.
func BatchContext(parent context.Context) context.Context {
	return context.WithValue(parent, detailKey{}, &detailBatch{ctx: parent, results: make(map[string]*detailReply)})
}
func (c *Client) songDetail(ctx context.Context, id string) (songDetail, error) {
	if v, e := strconv.ParseInt(id, 10, 64); e != nil || v <= 0 {
		return songDetail{}, errors.New("无效的歌曲编号")
	}
	batch, _ := ctx.Value(detailKey{}).(*detailBatch)
	if batch == nil {
		songs, e := c.fetchDetails(ctx, []string{id}, "")
		if e != nil {
			return songDetail{}, e
		}
		if v, ok := songs[id]; ok {
			return v, nil
		}
		return songDetail{}, errors.New("没有专辑信息")
	}
	batch.mu.Lock()
	r := batch.results[id]
	if r == nil {
		r = &detailReply{done: make(chan struct{})}
		batch.results[id] = r
		batch.waiting = append(batch.waiting, id)
		if len(batch.waiting) == 1 {
			go batch.send(c)
		}
	}
	batch.mu.Unlock()
	select {
	case <-ctx.Done():
		return songDetail{}, ctx.Err()
	case <-r.done:
		return r.song, r.err
	}
}

func (b *detailBatch) send(c *Client) {
	// Even a cold host gets one short window for simultaneously ready tracks.
	// While waiting for the host's rate limit, more IDs can join this request.
	select {
	case <-b.ctx.Done():
	case <-time.After(8 * time.Millisecond):
	}
	const host = "music.163.com"
	err := c.wait(b.ctx, host)
	b.mu.Lock()
	ids := b.waiting
	b.waiting = nil
	b.mu.Unlock()
	var songs map[string]songDetail
	if err == nil {
		songs, err = c.fetchDetails(b.ctx, ids, host)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range ids {
		r := b.results[id]
		var ok bool
		r.song, ok = songs[id]
		r.err = err
		if err == nil && !ok {
			r.err = errors.New("该曲目没有返回专辑信息")
		}
		if r.err != nil {
			delete(b.results, id)
		} else {
			b.recent = append(b.recent, id)
			if len(b.recent) > 48 {
				delete(b.results, b.recent[0])
				b.recent = b.recent[1:]
			}
		}
		close(r.done)
	}
}
func (c *Client) fetchDetails(ctx context.Context, ids []string, reserved string) (map[string]songDetail, error) {
	path := queryURL("https://music.163.com/api/song/detail/", map[string]string{"id": ids[0], "ids": "[" + strings.Join(ids, ",") + "]"})
	var raw []byte
	var err error
	if reserved == "" {
		raw, err = c.get(ctx, path, 5<<20)
	} else {
		raw, err = c.fetchPaced(ctx, path, 5<<20, reserved)
	}
	if err != nil {
		return nil, err
	}
	var data struct {
		Code  int
		Songs []songDetail
	}
	if err = json.Unmarshal(raw, &data); err != nil || data.Code != 0 && data.Code != 200 {
		return nil, errors.New("服务未能返回歌曲详情")
	}
	songs := make(map[string]songDetail, len(data.Songs))
	for _, s := range data.Songs {
		id := strconv.FormatInt(s.ID, 10)
		if s.ID == 0 && len(ids) == 1 && len(data.Songs) == 1 {
			id = ids[0]
		}
		songs[id] = s
	}
	return songs, nil
}
