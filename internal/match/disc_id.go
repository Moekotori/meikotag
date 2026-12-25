package match

import (
	"context"
	"crypto/sha1" // MusicBrainz Disc ID interoperability
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// TOC offsets are absolute CD sectors including the 150-sector lead-in.
// Only single-session audio TOCs are accepted.
type TOC struct {
	Starts  []int
	LeadOut int
}

func (t TOC) Validate() error {
	if len(t.Starts) < 1 || len(t.Starts) > 99 || t.LeadOut > 999*60*75 || t.LeadOut <= 150 {
		return errors.New("光盘曲数或结束扇区无效")
	}
	last := 149
	for _, s := range t.Starts {
		if s <= last || s >= t.LeadOut {
			return errors.New("音轨起点未递增或超出光盘长度")
		}
		last = s
	}
	return nil
}
func (t TOC) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "1 %d %d", len(t.Starts), t.LeadOut)
	for _, s := range t.Starts {
		b.WriteByte(' ')
		b.WriteString(strconv.Itoa(s))
	}
	return b.String()
}
func (t TOC) DiscID() string {
	if t.Validate() != nil {
		return ""
	}
	var b strings.Builder
	b.Grow(804)
	fmt.Fprintf(&b, "01%02X%08X", len(t.Starts), t.LeadOut)
	for i := range 99 {
		n := 0
		if i < len(t.Starts) {
			n = t.Starts[i]
		}
		fmt.Fprintf(&b, "%08X", n)
	}
	digest := sha1.Sum([]byte(b.String()))
	return strings.NewReplacer("+", ".", "/", "_", "=", "-").Replace(base64.StdEncoding.EncodeToString(digest[:]))
}

func (c *Client) DiscAlbums(ctx context.Context, toc TOC) ([]Album, error) {
	if err := toc.Validate(); err != nil {
		return nil, err
	}
	id := toc.DiscID()
	var data struct {
		ID       string
		Releases []mbRelease
	}
	path := queryURL("https://musicbrainz.org/ws/2/discid/"+id, map[string]string{"fmt": "json", "inc": "artist-credits labels release-groups"})
	if e := c.json(context.WithValue(ctx, albumRequest{}, true), path, &data); e != nil {
		if e == responseStatus(404) {
			return nil, errors.New("MusicBrainz 未收录这个 Disc ID，可改用专辑名查询")
		}
		return nil, e
	}
	if data.ID != "" && data.ID != id {
		return nil, errors.New("来源返回的光盘编号不同")
	}
	var out []Album
	for _, r := range data.Releases {
		if !releaseID.MatchString(r.ID) {
			continue
		}
		a := r.album()
		a.discID = id
		a.Count = len(toc.Starts)
		a.Note = strings.TrimSpace("Disc ID · " + id + "  " + a.Note)
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, errors.New("未找到对应的实体发行")
	}
	return out, nil
}
