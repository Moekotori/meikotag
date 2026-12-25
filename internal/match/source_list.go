package match

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
)

type SourceList struct {
	Source, ID, Name string
	Playlist         bool
	Tracks           []Candidate
	Count            int
	Warning          string
}

// Parse the provider's ID locally. Never follow a shared URL or carry its
// query parameters, credentials or redirect target into an API request.
func parseSourceList(source, raw string, playlist bool) (SourceList, error) {
	id := strings.TrimSpace(raw)
	bad := errors.New("请输入网易云音乐或 QQ 音乐的专辑、歌单编号或完整链接")
	if len(id) > 1024 || id == "" {
		return SourceList{}, bad
	}
	if strings.Contains(id, "://") {
		u, e := url.Parse(id)
		if e != nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return SourceList{}, bad
		}
		switch strings.ToLower(u.Hostname()) {
		case "music.163.com", "y.music.163.com", "m.music.163.com":
			source = NetEase
			if strings.HasPrefix(u.Fragment, "/") {
				u, e = url.Parse(u.Fragment)
				if e != nil {
					return SourceList{}, bad
				}
			}
			path := strings.Trim(strings.TrimPrefix(u.Path, "/m/"), "/")
			switch path {
			case "album":
				playlist = false
			case "playlist":
				playlist = true
			default:
				return SourceList{}, bad
			}
			id = u.Query().Get("id")
		case "y.qq.com", "i.y.qq.com":
			source = QQ
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) < 2 {
				return SourceList{}, bad
			}
			id = strings.TrimSuffix(parts[len(parts)-1], ".html")
			switch strings.ToLower(parts[len(parts)-2]) {
			case "album", "albumdetail", "albummid":
				playlist = false
			case "playlist", "playsquare", "taoge":
				playlist = true
			default:
				return SourceList{}, bad
			}
		default:
			return SourceList{}, bad
		}
	}
	if source != NetEase && source != QQ || !songID.MatchString(id) {
		return SourceList{}, bad
	}
	if source == NetEase || playlist {
		n, e := strconv.ParseUint(id, 10, 63)
		if e != nil || n == 0 {
			return SourceList{}, bad
		}
		id = strconv.FormatUint(n, 10)
	}
	return SourceList{Source: source, ID: id, Playlist: playlist}, nil
}

func (c *Client) SourceTracks(ctx context.Context, source, raw string, playlist bool) (SourceList, error) {
	out, e := parseSourceList(source, raw, playlist)
	if e != nil {
		return out, e
	}
	ctx = context.WithValue(ctx, albumRequest{}, true)
	if out.Source == NetEase {
		e = c.neteaseList(ctx, &out)
	} else {
		e = c.qqList(ctx, &out)
	}
	if e != nil {
		return out, e
	}
	if len(out.Tracks) == 0 {
		return out, errors.New("没有可核对的曲目，请检查编号、地区和分享权限")
	}
	if len(out.Tracks) > 2000 {
		return out, errors.New("来源列表超过 2,000 首，请选择较小的列表")
	}
	if out.Count > 0 && out.Count != len(out.Tracks) {
		out.Warning = fmt.Sprintf("仅取得 %d 首，来源声明 %d 首。缺失项不参与配对", len(out.Tracks), out.Count)
	}
	return out, nil
}

type listArtist struct{ Name string }

func (o *SourceList) appendSong(id, title, album string, ms int64, artists []listArtist, n int) {
	if len(o.Tracks) > 2000 || !songID.MatchString(id) || id == "0" || strings.TrimSpace(title) == "" {
		return
	}
	var names []string
	for _, a := range artists {
		if s := strings.TrimSpace(a.Name); s != "" {
			names = append(names, html.UnescapeString(s))
		}
	}
	v := newCandidate(o.Source, id, html.UnescapeString(title), strings.Join(names, " / "), html.UnescapeString(album), ms)
	if len(names) > 1 {
		v.Tags["ARTIST"] = names
	}
	// Album sequence is useful evidence. Playlist position is not.
	if !o.Playlist {
		numeric(v.Tags, "TRACKNUMBER", n)
	}
	o.Tracks = append(o.Tracks, v)
}

type netListSong struct {
	ID, Duration, DT int64
	No               int
	Name             string
	Artists, AR      []listArtist
	Album, AL        struct{ Name string }
}
type netListData struct {
	Name             string
	Size, TrackCount int
	Songs, Tracks    []netListSong
	TrackIDs         []struct{ ID int64 }
}

func (c *Client) neteaseList(ctx context.Context, o *SourceList) error {
	path := "https://music.163.com/api/album/" + o.ID
	if o.Playlist {
		path = queryURL("https://music.163.com/api/playlist/detail", map[string]string{"id": o.ID, "n": "2000"})
	}
	var data struct {
		Code                    int
		Album, Result, Playlist netListData
		Songs                   []netListSong
	}
	if e := c.json(ctx, path, &data); e != nil {
		return e
	}
	if data.Code == -462 {
		return errors.New("网易云音乐要求账号验证（-462），无法匿名读取。可导入已有 CSV 或 TSV 曲目表")
	}
	if data.Code != 200 {
		return fmt.Errorf("来源返回状态 %d", data.Code)
	}
	v, tracks := data.Album, data.Album.Songs
	if o.Playlist {
		v = data.Result
		if len(v.Tracks) == 0 {
			v = data.Playlist
		}
		tracks = v.Tracks
	} else if len(tracks) == 0 {
		tracks = data.Songs
	}
	o.Name = v.Name
	o.Count = max(v.TrackCount, v.Size, len(v.TrackIDs), len(tracks))
	for _, s := range tracks {
		if s.Duration == 0 {
			s.Duration = s.DT
		}
		if len(s.Artists) == 0 {
			s.Artists = s.AR
		}
		if s.Album.Name == "" {
			s.Album = s.AL
		}
		o.appendSong(strconv.FormatInt(s.ID, 10), s.Name, s.Album.Name, s.Duration, s.Artists, s.No)
	}
	return nil
}

type qqListSong struct {
	Songmid, Mid, Songname, Name, Albumname string
	Songid, ID, Interval                    int64
	IndexAlbum                              int `json:"index_album"`
	Singer                                  []listArtist
	Album                                   struct{ Name string }
}
type qqListData struct {
	Name, Dissname               string
	TotalSongNum, Songnum, Total int
	List, Songlist               []qqListSong
}

func (c *Client) qqList(ctx context.Context, o *SourceList) error {
	path := "https://c.y.qq.com/v8/fcg-bin/fcg_v8_album_info_cp.fcg"
	q := map[string]string{"format": "json", "platform": "yqq", "inCharset": "utf-8", "outCharset": "utf-8"}
	if o.Playlist {
		path = "https://c.y.qq.com/qzone/fcg-bin/fcg_ucc_getcdinfo_byids_cp.fcg"
		q["disstid"] = o.ID
		q["type"] = "1"
		q["json"] = "1"
		q["onlysong"] = "0"
		q["nosign"] = "1"
	} else if _, e := strconv.ParseUint(o.ID, 10, 63); e == nil {
		q["albumid"] = o.ID
	} else {
		q["albummid"] = o.ID
	}
	var data struct {
		Code, Subcode int
		Data          qqListData
		CDList        []qqListData
	}
	if e := c.json(ctx, queryURL(path, q), &data); e != nil {
		return e
	}
	if data.Code != 0 || data.Subcode != 0 {
		return fmt.Errorf("来源返回状态 %d / %d", data.Code, data.Subcode)
	}
	v := data.Data
	if o.Playlist && len(data.CDList) > 0 {
		v = data.CDList[0]
	}
	o.Name = v.Name
	if o.Name == "" {
		o.Name = v.Dissname
	}
	tracks := v.List
	if len(tracks) == 0 {
		tracks = v.Songlist
	}
	o.Count = max(v.TotalSongNum, v.Songnum, v.Total, len(tracks))
	for _, s := range tracks {
		if s.Songmid == "" {
			s.Songmid = s.Mid
		}
		if s.Songname == "" {
			s.Songname = s.Name
		}
		if s.Albumname == "" {
			s.Albumname = s.Album.Name
		}
		before := len(o.Tracks)
		o.appendSong(s.Songmid, s.Songname, s.Albumname, s.Interval*1000, s.Singer, s.IndexAlbum)
		if n := max(s.Songid, s.ID); n > 0 && len(o.Tracks) > before {
			o.Tracks[before].NumericID = strconv.FormatInt(n, 10)
		}
	}
	return nil
}
