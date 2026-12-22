package library

import (
	"math"
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestTrackOrder(t *testing.T) {
	cases := []struct {
		order Order
		want  []int64
	}{{IDRange(13, 4, false), []int64{13, 14, 15, 16}}, {IDRange(13, 4, true), []int64{16, 15, 14, 13}}, {IDRange(13, 0, true), nil}, {IDs([]int64{2, 5, 1}), []int64{2, 5, 1}}}
	for _, tc := range cases {
		o := tc.order
		if !slices.Equal(o.All(), tc.want) || o.Index(99) != -1 || o.Index(math.MinInt64) != -1 {
			t.Fatal(o)
		}
		for i, id := range tc.want {
			if o.Index(id) != i || o.At(i) != id {
				t.Fatal(i, id)
			}
		}
		if o.Len() >= 2 {
			page := o.Copy(1, 3)
			if !slices.Equal(page, tc.want[1:3]) {
				t.Fatal(page)
			}
			page[0] = -1
			if o.At(1) == -1 {
				t.Fatal("batch changed the view")
			}
		}
	}
	var o Order
	for _, id := range []int64{1, 2, math.MaxUint32} {
		o.add(id)
	}
	if o.wide != nil || o.Index(1<<32+1) != -1 || o.Index(-1) != -1 {
		t.Fatal("narrow ID alias")
	}
	for _, id := range []int64{math.MaxUint32 + 1, -2, math.MaxInt64} {
		o.add(id)
	}
	if o.compact != nil || !slices.Equal(o.All(), []int64{1, 2, math.MaxUint32, math.MaxUint32 + 1, -2, math.MaxInt64}) {
		t.Fatal(o)
	}
}

func TestSparseOrderInStore(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	tracks := []media.Summary{{Path: "a.mp3", Title: "a", HasLyrics: true}, {Path: "b.mp3", Title: "b"}, {Path: "c.mp3", Title: "c", HasLyrics: true}, {Path: "d.mp3", Title: "d"}}
	if err := s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, []int64{2}); err != nil {
		t.Fatal(err)
	}
	r, e := s.Query(ctx, Query{Desc: true})
	if e != nil || r.IDs.step != 0 || !slices.Equal(r.IDs.All(), []int64{4, 3, 1}) {
		t.Fatal(r, e)
	}
	r, e = s.Query(ctx, Query{Filter: "lyrics"})
	if e != nil || cap(r.IDs.compact) != 1 || r.IDs.At(0) != 4 {
		t.Fatal(r, e)
	}
	if _, e = s.db.Exec("UPDATE tracks SET id=? WHERE id=4", int64(math.MaxUint32+1)); e != nil {
		t.Fatal(e)
	}
	r, e = s.Query(ctx, Query{Sort: "title"})
	if e != nil || !slices.Equal(r.IDs.All(), []int64{1, 3, math.MaxUint32 + 1}) {
		t.Fatal(r, e)
	}
}

func TestEchoOrderNotMixedWithOtherBatches(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if err := s.Put([]media.Summary{{Path: "a.mp3", Title: "b"}, {Path: "b.mp3", Title: "a"}, {Path: "c.mp3", Title: "c"}, {Path: "d.mp3", Title: "d"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO echo_links VALUES(1,'one','a','aa','old'), (2,'one','b','bb','new'),(2,'two','x','xx','new'),(3,'two','c','cc','new')`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPreference("echoBatch", "new"); err != nil {
		t.Fatal(err)
	}
	check := func(q Query, ids ...int64) Order {
		t.Helper()
		q.Filter = "echo"
		r, err := s.Query(ctx, q)
		if err != nil || !slices.Equal(r.IDs.All(), ids) {
			t.Fatalf("%+v got %v err %v", q, r.IDs.All(), err)
		}
		for i, id := range ids {
			if r.IDs.Index(id) != i {
				t.Fatal("wrong index", id)
			}
		}
		if r.IDs.Index(1) != -1 {
			t.Fatal("unexpected id")
		}
		return r.IDs
	}
	if check(Query{Desc: true}, 3, 2).step != -1 {
		t.Fatal("expected a reversed range")
	}
	check(Query{Text: "a"}, 2)
	check(Query{Sort: "title"}, 2, 3)
	if _, err := s.db.Exec(`UPDATE echo_links SET track_id=4 WHERE track_id=3`); err != nil {
		t.Fatal(err)
	}
	check(Query{}, 2, 4)
	check(Query{Desc: true}, 4, 2)
}
