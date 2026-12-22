package match

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"meikotag/internal/lazyregexp"
	"meikotag/internal/media"
)

const QQ = "QQ 音乐"
const AMLL = "AMLL"

var songID = lazyregexp.New(`^[a-zA-Z0-9]{1,32}$`)

func (c *Client) qq(ctx context.Context, q Query) ([]Candidate, error) {
	var data struct {
		Code int
		Data struct {
			Song struct {
				List []struct {
					Songmid, Songname, Albumname, Albummid string
					Songid, Interval                       int64
					Singer                                 []struct{ Name string }
				}
			}
		}
	}
	uri := queryURL("https://c.y.qq.com/soso/fcgi-bin/client_search_cp", map[string]string{"format": "json", "w": strings.TrimSpace(q.Title + " " + q.Artist), "p": "1", "n": "12"})
	if err := c.json(ctx, uri, &data); err != nil {
		return nil, err
	}
	if data.Code != 0 {
		return nil, fmt.Errorf("服务状态 %d", data.Code)
	}
	var out []Candidate
	for _, x := range data.Data.Song.List {
		if !songID.MatchString(x.Songmid) || x.Songname == "" {
			continue
		}
		var artists []string
		for _, v := range x.Singer {
			if v.Name != "" {
				artists = append(artists, html.UnescapeString(v.Name))
			}
		}
		item := newCandidate(QQ, x.Songmid, html.UnescapeString(x.Songname), strings.Join(artists, " / "), html.UnescapeString(x.Albumname), x.Interval*1000)
		if len(artists) > 1 {
			item.Tags["ARTIST"] = artists
		}
		if x.Songid > 0 {
			item.NumericID = strconv.FormatInt(x.Songid, 10)
		}
		if songID.MatchString(x.Albummid) {
			item.ArtURL = "https://y.gtimg.cn/music/photo_new/T002R800x800M000" + x.Albummid + ".jpg"
		}
		out = append(out, item)
	}
	return out, nil
}
func (c *Client) qqLyrics(ctx context.Context, x *Candidate) error {
	var v struct {
		Code, Retcode int
		Lyric, Trans  string
	}
	path := queryURL("https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg", map[string]string{"songmid": x.ID, "format": "json", "nobase64": "1"})
	if err := c.json(ctx, path, &v); err != nil {
		return err
	}
	if v.Code != 0 || v.Retcode != 0 {
		return fmt.Errorf("歌词服务状态 %d / %d", v.Code, v.Retcode)
	}
	x.Lyrics = html.UnescapeString(v.Lyric)
	x.Translation = html.UnescapeString(v.Trans)
	return nil
}

// AMLL uses a platform track ID, never a local filename. Keep the full
// TTML (including voices, translations and word timings) intact.
func (c *Client) FetchAMLL(ctx context.Context, x Candidate) (string, error) {
	dir, id := "ncm-lyrics", x.ID
	switch x.Source {
	case NetEase:
	case QQ:
		dir = "qq-lyrics"
		id = x.NumericID
	case ITunes:
		dir = "am-lyrics"
	default:
		return "", errors.New("此来源没有可用于 AMLL 的歌曲编号")
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil || id == "0" {
		return "", errors.New("无有效平台歌曲编号")
	}
	url := "https://raw.githubusercontent.com/amll-dev/amll-ttml-db/refs/heads/main/" + dir + "/" + id + ".ttml"
	data, err := c.get(ctx, url, media.MaxText)
	if err != nil {
		if err.Error() == "HTTP 404" {
			return "", errors.New("AMLL 未收录该编号")
		}
		return "", err
	}
	var doc struct {
		XMLName xml.Name   `xml:"tt"`
		Lines   []struct{} `xml:"body>div>p"`
	}
	if xml.Unmarshal(data, &doc) != nil || len(doc.Lines) == 0 {
		return "", errors.New("未识别到有效的 TTML 歌词")
	}
	return string(data), nil
}
