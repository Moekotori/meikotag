package match

import (
	"net/http"
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestSkipInstrumentalSources(t *testing.T) {
	for _, title := range []string{"白帆 (伴奏)", "Sea_Instrumental", "Blue (Off Vocal)", "木漏れ日 カラオケ", "Song - Inst."} {
		if !Instrumental(title) {
			t.Fatal(title)
		}
	}
	if Instrumental("For the instrumentalist") {
		t.Fatal("matched part of a word")
	}
	c := NewClient()
	c.http.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected lyric request %s", r.URL)
		return nil, http.ErrNotSupported
	})
	cand := Candidate{Source: QQ, Title: "Sea (Instrumental)", Lyrics: "not this", WordLyrics: "this either", Tags: media.Tags{"GENRE": {"Pop"}, "LYRICS": {"embedded"}}}
	opt := Options{AMLL: true, Routes: Routes{Lyrics: LRCLib}}
	if opt.Routes.permits(LRCLib, TagsAndCover, opt) || !slices.Equal(opt.Routes.categories(TagsAndCover), []string{OnlyTags, OnlyCover}) {
		t.Fatal("bad categories")
	}
	resolved := c.ResolveWith(t.Context(), cand, TagsAndCover, opt)
	resolved.Cover = []byte("cover")
	p := resolved.ForTrack(TagsAndCover, media.Record{}, false)
	if !p.ChangeCover || p.Tags.First("GENRE") != "Pop" || len(p.Tags) != 1 {
		t.Fatal("leaked lyrics or lost remaining fields", p)
	}
}
