package library

import (
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestDamagedDraftDoesNotBlockList(t *testing.T) {
	s := newStore(t)
	if err := s.Put([]media.Summary{{Path: "a.mp3", Title: "原曲名"}, {Path: "b.mp3"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO drafts VALUES(1,0,0,'','{',0,NULL),(2,0,0,'','{"TITLE":["新曲名"]}',0,NULL)`); err != nil {
		t.Fatal(err)
	}
	views, err := s.DraftViews(t.Context(), []int64{1, 2})
	if err != nil || len(views) != 2 || views[1].Track.Title != "原曲名" || views[2].Track.Title != "新曲名" {
		t.Fatal(views, err)
	}
	if _, err := s.ReadDraft(t.Context(), 1); err == nil {
		t.Fatal("damaged draft must still fail on open")
	}
}

func TestDraftMembership(t *testing.T) {
	s := newStore(t)
	data := []media.Summary{
		{ID: 1, Path: "track01.mp3", Title: "暮色", Artist: "A", Format: "MP3"},
		{ID: 2, Path: "track02.mp3", Title: "星海明灯", Artist: "B", Album: "夜", HasCover: true, HasLyrics: true, Format: "MP3"},
		{ID: 3, Path: "track03.mp3", Title: "星海明灯", Artist: "C", Album: "晨", Format: "MP3"},
	}
	if err := s.Put(data); err != nil {
		t.Fatal(err)
	}
	views := []*DraftView{
		ProjectDraft(data[0], media.Tags{"TITLE": {"星海明灯"}, "ARTIST": {"Café", "主唱"}, "ALBUM": {"夜"}}, true, true),
		ProjectDraft(data[1], media.Tags{"TITLE": {"归途"}, "ARTIST": nil}, false, false),
	}
	check := func(q Query, want ...int64) {
		t.Helper()
		r, err := s.QueryWithDrafts(t.Context(), q, []int64{1, 2}, views...)
		if err != nil || !slices.Equal(r.IDs.All(), want) {
			t.Fatalf("%+v: %v want %v, %v", q, r.IDs.All(), want, err)
		}
	}
	check(Query{Text: "星海"}, 1, 3)
	check(Query{Text: "星海", Filter: "dirty", Sort: "title"}, 1)
	check(Query{Text: "暮色"})
	check(Query{Text: "星海 夜 主唱"}, 1)
	check(Query{Text: "track01"}, 1)
	check(Query{Text: "归途", Filter: "cover"}, 2)
	check(Query{Text: "星海", Filter: "cover"}, 3)
	check(Query{Filter: "lyrics", Desc: true}, 3, 2)
	check(Query{Filter: "hasLyrics"}, 1)
	check(Query{Filter: "hasCover", Text: "星海"}, 1)
	check(Query{Filter: "missingArtist", Text: "归途"}, 2)
	check(Query{Filter: "missingAlbum"})
	check(Query{Filter: "tags"}, 2)
	if s.FTS() {
		check(Query{Text: "CAFE 明灯 MP3"}, 1)
	}
	s.fts = false
	check(Query{Text: "星海"}, 1, 3)
	check(Query{Text: "暮色"})
	check(Query{Filter: "dirty", Text: "主唱 夜"}, 1)
}

func TestSidebarTagFilters(t *testing.T) {
	s := newStore(t)
	data := []media.Summary{
		{ID: 1, Path: "a.mp3", LibraryTitle: "来自曲库", Artist: "甲", Album: "春", HasLyrics: true},
		{ID: 2, Path: "b.mp3", Title: "月", Album: "夏", HasCover: true},
		{ID: 3, Path: "c.mp3", Title: "夜", Artist: "乙"},
	}
	if err := s.Put(data); err != nil {
		t.Fatal(err)
	}
	// Still incomplete, but the missing field changes from title to album.
	view := ProjectDraft(data[0], media.Tags{"TITLE": {"星"}, "ALBUM": nil}, true, false)
	for _, tc := range []struct {
		filter        string
		saved, edited []int64
	}{
		{"missingTitle", []int64{1}, nil},
		{"missingArtist", []int64{2}, []int64{2}},
		{"missingAlbum", []int64{3}, []int64{3, 1}},
		{"hasLyrics", []int64{1}, []int64{1}},
		{"hasCover", []int64{2}, []int64{2}},
	} {
		q := Query{Filter: tc.filter, Desc: true}
		r, err := s.Query(t.Context(), q)
		if err != nil || !slices.Equal(r.IDs.All(), tc.saved) {
			t.Fatalf("%s saved: %v, %v", tc.filter, r.IDs.All(), err)
		}
		r, err = s.QueryWithDrafts(t.Context(), q, []int64{1}, view)
		if err != nil || !slices.Equal(r.IDs.All(), tc.edited) {
			t.Fatalf("%s edited: %v, %v", tc.filter, r.IDs.All(), err)
		}
	}
}
