package match

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Search keys belong to the invoking dialog only. Never share authenticated
// responses with the public URL cache, follow redirects or log request bodies.
func (c *Client) privateJSON(ctx context.Context, req *http.Request, out any) error {
	host := req.URL.Host
	if req.URL.Scheme != "https" || req.URL.User != nil || (host != "api.discogs.com" && host != "api.acoustid.org") {
		return errors.New("无效的查询地址")
	}
	if err := c.wait(ctx, host); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case c.slots <- struct{}{}:
	}
	defer func() { <-c.slots }()
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = 15 * time.Second
	req.Header.Set("User-Agent", serviceAgent)
	res, e := client.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("查询失败或连接超时")
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode == 503 {
		seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		c.mu.Lock()
		c.last[host] = time.Now().Add(time.Duration(min(120, max(3, seconds))) * time.Second)
		c.mu.Unlock()
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return errors.New("服务拒绝请求，请检查查询密钥或访问权限")
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("查询失败 · HTTP %d", res.StatusCode)
	}
	const limit = 5 << 20
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
		return errors.New("服务返回的数据过大或无法识别")
	}
	return nil
}
