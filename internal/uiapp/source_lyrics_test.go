package uiapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

type listStub struct{ onlineClient }

func (listStub) SourceTracks(ctx context.Context, source, raw string, playlist bool) (match.SourceList, error) {
	v := match.Candidate{Source: source, ID: "42", Query: match.Query{Title: "Sample", Millis: 1000}, Tags: media.Tags{"TITLE": {"Sample"}}}
	return match.SourceList{Source: source, ID: raw, Name: "Set", Playlist: playlist, Tracks: []match.Candidate{v}}, nil
}
func (listStub) ResolveWith(ctx context.Context, c match.Candidate, scope string, _ match.Options) match.Resolved {
	if scope != match.OnlyLyrics {
		panic("unexpected scope")
	}
	c.Lyrics = "test"
	return match.Resolved{Candidate: c}
}

func TestLyricListView(t *testing.T) {
	path := tempWave(t)
	r, e := media.Read(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Sample"}}}, true); e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.online = listStub{}
	w := &organizer{mode: sourceLyricsMode, ids: []int64{a.current.Peek().record.ID}, sourceLyrics: &sourceLyrics{input: "42", provider: match.NetEase, all: true, empty: true}}
	a.c.Post(func() { a.organizer.Set(w) })
	tt.Advance(time.Second)
	if err := tt.Click("配对并查询歌词"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return len(w.sourceLyrics.links) > 0 })
	captureTagReview(t, tt, "lyrics-list")
	if err := tt.Click("使用整个当前列表"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("预览当前分类"); ok {
		t.Fatal("scope changed but results still actionable")
	}
	if err := tt.Click("使用整个当前列表"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	for _, check := range []string{"仅问题", "仅原文", "缺翻译", "缺逐字"} {
		if len(w.sourceLyrics.filtered(check)) != 1 {
			t.Fatal(check)
		}
	}
	if e := tt.Click("预览当前分类"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	row := a.plan.Peek().rows[0]
	if len(row.proposal.Tags) != 1 || row.proposal.Tags.First("LYRICS") != "test" || !row.selected {
		t.Fatal(row)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}
func TestLyricListImport(t *testing.T) {
	path := tempWave(t)
	table := filepath.Join(t.TempDir(), "release.tsv")
	if err := os.WriteFile(table, []byte("ID\tTITLE\tMS\n3327\tprivate-wave\t1000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.online = listStub{}
	w := &organizer{mode: sourceLyricsMode, ids: []int64{a.active.Peek()}, sourceLyrics: &sourceLyrics{provider: match.NetEase, table: table, empty: true}}
	a.c.Post(func() { a.organizer.Set(w) })
	tt.Advance(time.Second)
	if err := tt.Click("配对并查询歌词"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return len(w.sourceLyrics.links) > 0 })
	s := w.sourceLyrics
	if s.source.Name != "release.tsv" || len(s.source.Tracks) != 1 || s.source.Tracks[0].ID != "3327" {
		t.Fatal(s.source)
	}
	if err := tt.Click("改用编号或链接"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if _, ok := tt.Find("预览当前分类"); ok {
		t.Fatal("stale preview")
	}
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestLyricListIssues(t *testing.T) {
	v := sourceLyrics{files: []media.Record{{Summary: media.Summary{Millis: 6000}}}, links: []organize.Link{{Index: 0, Trusted: true}}, results: []*match.Resolved{{}}, source: match.SourceList{Tracks: []match.Candidate{{Query: match.Query{Millis: 500}}}}}
	s := strings.Join(v.issues(0), "-")
	if !strings.Contains(s, "无结果") || !strings.Contains(s, "时长冲突") {
		t.Fatal(s)
	}
}
