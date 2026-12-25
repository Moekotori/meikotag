package match

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"testing"
)

func TestArtistPortrait(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	const candidate = `{"id":1,"name":"Sea","alias":["Ocean"],"img1v1Url":"http://p1.music.126.net/a.jpg"}`
	for _, tc := range []struct {
		name, items string
		want        bool
	}{
		{"ocean", candidate, true},
		{"Se", candidate, false},
		{"Sea", candidate + `,{"id":2,"name":"Sea"}`, false},
		{"Sea", `{"id":2,"name":"Sea","img1v1Url":"https://example.com/x.jpg"}`, false},
		{"群星", candidate, false},
	} {
		c := NewClient()
		downloads := 0
		c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "music.163.com" {
				if r.URL.Query().Get("type") != "100" || r.URL.Query().Get("s") != tc.name || tc.name == "群星" {
					t.Fatal(r.URL)
				}
				return jsonReply(200, `{"code":200,"result":{"artists":[`+tc.items+`]}}`)
			}
			downloads++
			if r.URL.String() != "https://p1.music.126.net/a.jpg?param=560y560" {
				t.Fatal(r.URL)
			}
			return jsonReply(200, img.String())
		})
		b, err := c.ArtistPortrait(t.Context(), tc.name)
		if err != nil || (downloads > 0) != tc.want || (len(b) > 0) != tc.want {
			t.Fatal(tc.name, len(b), downloads, err)
		}
	}
}

func TestArtistPortraitRateLimit(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 80, 80))); err != nil {
		t.Fatal(err)
	}
	c := NewClient()
	primary := 0
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "music.163.com":
			primary++
			return jsonReply(200, `{"code":406}`)
		case "api.deezer.com":
			if r.URL.Query().Get("q") == "Band" {
				return jsonReply(200, `{"data":[{"id":1,"name":"Band","nb_album":2,"picture_big":"https://cdn-images.dzcdn.net/images/artist/abc/test.jpg"}]}`)
			}
			return jsonReply(200, `{"data":[{"id":2,"name":"Duo","nb_album":2,"picture_big":"https://cdn-images.dzcdn.net/images/artist/abc/test.jpg"},{"id":3,"name":"Duo"}]}`)
		case "cdn-images.dzcdn.net":
			return jsonReply(200, img.String())
		}
		t.Fatal(r.URL)
		return nil, nil
	})
	if b, e := c.ArtistPortrait(t.Context(), "Band"); e != nil || !bytes.Equal(b, img.Bytes()) {
		t.Fatal(len(b), e)
	}
	if b, e := c.ArtistPortrait(t.Context(), "Duo"); e != nil || len(b) != 0 || primary != 1 {
		t.Fatal(primary, len(b), e)
	}
}
