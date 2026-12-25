package match

import (
	"net/http"
	"strings"
	"testing"
)

func TestSourceTracksFromTable(t *testing.T) {
	table, err := SourceTable(NetEase, "\ufeffID,曲名,歌手,专辑,MS,TRACK\n7,\"Title, A\",Q,X,1234,2\n7,T,Q,X,1234,3", false)
	if err != nil || len(table.Tracks) != 2 || table.Tracks[0].Title != "Title, A" || table.Tracks[1].Tags.First("TRACKNUMBER") != "3" || table.Tracks[0].Millis != 1234 {
		t.Fatal(table, err)
	}
	table, err = SourceTable(QQ, "MID\tID\tTITLE\tTRACK\nsongMid\t8\tTitle\t6", true)
	if err != nil || len(table.Tracks) != 1 || table.Tracks[0].ID != "songMid" || table.Tracks[0].NumericID != "8" || table.Tracks[0].Tags.First("TRACKNUMBER") != "" {
		t.Fatal(table, err)
	}
	for _, text := range []string{"ID,TITLE\n-1,X", "ID,TITLE\nhttp://bad,X", "ID,ID,TITLE\n2,2,T", "TITLE,ARTIST\nX,Y", "ID,TITLE,MS\n1,x,-1", "ID,TITLE\n1,x,y"} {
		if _, e := SourceTable(NetEase, text, false); e == nil {
			t.Fatal("accepted", text)
		}
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(req *http.Request) (*http.Response, error) {
		return jsonReply(200, `{"code":-462}`)
	})
	if _, e := c.SourceTracks(t.Context(), NetEase, "1234", false); e == nil || !strings.Contains(e.Error(), "曲目表") {
		t.Fatal(e)
	}
}

func TestSourceTracks(t *testing.T) {
	for _, v := range []struct {
		url, host, body string
		playlist        bool
	}{
		{"https://music.163.com/#/playlist?id=34&foo=secret", "music.163.com", `{"code":200,"result":{"name":"Set","trackCount":3,"tracks":[{"id":17,"name":"One","dt":1000,"ar":[{"name":"A"}]},{"id":17,"name":"One","dt":1000}]}}`, true},
		{"https://music.163.com/album?id=14", "music.163.com", `{"code":200,"album":{"name":"Set","songs":[{"id":17,"name":"One","duration":1000,"no":2}]}}`, false},
		{"https://y.qq.com/n/ryqq/albumDetail/abc456", "c.y.qq.com", `{"code":0,"data":{"list":[{"songmid":"ID","songname":"One","interval":1,"singer":[{"name":"Artist"}]}]}}`, false},
		{"https://y.qq.com/n/ryqq/playlist/134", "c.y.qq.com", `{"code":0,"cdlist":[{"dissname":"Test","songlist":[{"mid":"ID2","name":"One","interval":1}]}]}`, true},
	} {
		c := NewClient()
		c.http.Transport = mockTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Hostname() != v.host || strings.Contains(req.URL.String(), "secret") {
				t.Fatal(req.URL)
			}
			return jsonReply(200, v.body)
		})
		list, e := c.SourceTracks(t.Context(), QQ, v.url, !v.playlist)
		if e != nil || len(list.Tracks) == 0 || list.Playlist != v.playlist || list.Tracks[0].Title != "One" || list.Tracks[0].Millis != 1000 {
			t.Fatal(list, e)
		}
		if v.playlist && list.Source == NetEase && (len(list.Tracks) != 2 || list.Warning == "") {
			t.Fatal(list)
		}
	}
	for _, raw := range []string{"file:///song", "https://user@music.163.com/album?id=9", "https://other.example/playlist/42", "../album/2", "https://music.163.com/song?id=1"} {
		if _, e := parseSourceList(NetEase, raw, true); e == nil {
			t.Fatal(raw)
		}
	}
}
