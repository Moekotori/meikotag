package uiapp

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"testing"
	"time"
)

type boardClient struct {
	onlineClient
	lookups, tracks int
}

func (c *boardClient) Albums(ctx context.Context, provider, q, region string) ([]match.Album, error) {
	c.lookups++
	return []match.Album{{Source: provider, ID: "chosen", Title: "Unpinned"}}, ctx.Err()
}
func (c *boardClient) AlbumTracks(ctx context.Context, a match.Album) ([]match.Candidate, error) {
	c.tracks++
	n := 2
	if a.ID == "chosen" {
		n = 1
	}
	var list []match.Candidate
	for i := 1; i <= n; i++ {
		list = append(list, match.Candidate{Tags: media.Tags{"TITLE": {fmt.Sprintf("Song %d", i)}, "LABEL": {a.ID}, "MUSICBRAINZ_ALBUMID": {a.ID}, "TRACKNUMBER": {fmt.Sprint(i)}}})
	}
	return list, ctx.Err()
}
func TestDirectoryReview(t *testing.T) {
	client := &boardClient{}
	var paths []string
	for i := 0; i < 3; i++ {
		p := tempWave(t)
		r, e := media.Read(p)
		if e != nil {
			t.Fatal(e)
		}
		n := i%2 + 1
		tags := media.Tags{"ALBUM": {"Set"}, "TRACKNUMBER": {fmt.Sprint(n)}, "TITLE": {fmt.Sprintf("Song %d", n)}}
		if i < 2 {
			tags["MUSICBRAINZ_ALBUMID"] = []string{"known"}
		}
		if _, _, e := media.Save(t.Context(), r, media.Patch{Tags: tags}, true); e != nil {
			t.Fatal(e)
		}
		paths = append(paths, p)
	}
	a, tt := newTestView(t, paths...)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == 3 && a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek()
	})
	a.online = client
	tt.Key(ui.Cmd|ui.Alt, ui.KeyA)
	tt.Advance(time.Second)
	if err := tt.Click("分组并查询"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { w := a.organizer.Peek(); return w != nil && w.board != nil && len(w.board.groups) == 2 })
	captureTagReview(t, tt, "releases")
	w := a.organizer.Peek()
	b := w.board
	if client.lookups != 1 || client.tracks != 1 {
		t.Fatal(client)
	}
	j := 0
	if b.groups[j].chosen.ID != "" {
		j = 1
	}
	if b.groups[j].checked || len(b.groups[j].options) != 1 {
		t.Fatal(b.groups[j])
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "取消全选")
	clickControl(t, tt, "全选可用发行")
	if b.groups[j].checked || !b.groups[1-j].checked {
		t.Fatal("only resolved releases should be selected")
	}
	if err := b.retry(t.Context(), client, j, b.groups[j].query, b.groups[j].options[0]); err != nil {
		t.Fatal(err)
	}
	if client.tracks != 2 || client.lookups != 1 || !b.groups[j].checked {
		t.Fatal(b.groups[j], client)
	}
	a.c.Post(func() { a.reviewReleases(w, -1) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	plan := a.plan.Peek()
	if len(plan.rows) != 3 || len(plan.links) != 0 || len(plan.opt.groups) != 2 {
		t.Fatal(len(plan.rows), len(plan.links))
	}
	for _, r := range plan.rows {
		id := first(r.original.Tags.First("MUSICBRAINZ_ALBUMID"), "chosen")
		if !r.selected || r.proposal.Tags.First("LABEL") != id {
			t.Fatalf("%s %s %s %+v", r.problem, r.caution, r.note, r.proposal.Tags)
		}
	}
	a.c.Post(func() { a.acceptPlan(plan) })
	eventually(t, tt, func() bool { return len(a.drafts) == 3 && a.organizer.Peek() == w })
	if len(tt.Untracked()) != 0 {
		t.Fatal(tt.Untracked())
	}
}
