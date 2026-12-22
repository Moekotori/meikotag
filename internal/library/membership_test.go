package library

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestIndexedMembership(t *testing.T) {
	s := newStore(t)
	// Exercise partial words, bit 63, long gaps, multiple keyset reads,
	// discontinuous rowids above 32 bits and duplicate ECHO references.
	const base = int64(math.MaxUint32) + 500
	_, err := s.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM n WHERE i<15000)
		INSERT INTO tracks(id,path,size,modified,title,artist,album,format,ms,lyrics,cover)
		SELECT ?+i,i||'.wav',10,5,'a','b','c','WAV',120000,i%5=1,1
		FROM n WHERE i NOT BETWEEN 2500 AND 3199`, base)
	if err != nil {
		t.Fatal(err)
	}
	if s.fts {
		if _, err = s.db.Exec("INSERT INTO names(rowid,words) SELECT id,'a' FROM tracks"); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.db.Exec(`INSERT INTO echo_links SELECT id,'one',path,path,'batch' FROM tracks WHERE lyrics=0;
		INSERT INTO echo_links SELECT id,'two',path,path,'batch' FROM tracks WHERE lyrics=0 AND id%13=0;
		INSERT INTO prefs VALUES('echoBatch','batch')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, filter := range []string{"all", "lyrics", "echo"} {
		var want []int64
		for i := 0; i <= 15000; i++ {
			if (i < 2500 || i > 3199) && (filter == "all" || i%5 != 1) {
				want = append(want, base+int64(i))
			}
		}
		for _, desc := range []bool{false, true} {
			if desc {
				slices.Reverse(want)
			}
			q := Query{Filter: filter, Desc: desc}
			got, err := s.Query(t.Context(), q)
			o := got.IDs
			if err != nil || o.members == nil || o.Len() != len(want) || !slices.Equal(o.All(), want) {
				t.Fatalf("query %+v got %d want %d, %v", q, o.Len(), len(want), err)
			}
			q.Text = "a"
			search, err := s.Query(t.Context(), q)
			if err != nil || search.IDs.members == nil || !slices.Equal(search.IDs.All(), want) {
				t.Fatalf("broad search %+v got %d want %d: %v", q, search.IDs.Len(), len(want), err)
			}
			for i, id := range want {
				if o.At(i) != id || o.Index(id) != i {
					t.Fatalf("%+v: position %d id %d", q, i, id)
				}
			}
			for _, id := range []int64{base - 1, base + 2678, base + 15001, math.MinInt64, math.MaxInt64} {
				if o.Index(id) != -1 {
					t.Fatal(q, id)
				}
			}
			for lo := 0; lo < o.Len(); lo += 96 {
				hi := min(lo+96, o.Len())
				if !slices.Equal(o.Copy(lo, hi), want[lo:hi]) {
					t.Fatal(q, lo, hi)
				}
			}
			if len(o.Copy(o.Len(), o.Len())) != 0 {
				t.Fatal("nonempty end range")
			}
			for id := range o.Range(8191, 8200) {
				if id != want[8191] {
					t.Fatal("early stop")
				}
				break
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Query(ctx, Query{Filter: "lyrics"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if fitsMembership(-100, 5000, 5000) || fitsMembership(0, math.MaxInt64, 10000) || fitsMembership(0, 200, 50) {
		t.Fatal("sparse or small results should use the ID vector")
	}
}

func TestDraftQuery(t *testing.T) {
	s := newStore(t)
	if err := s.Put([]media.Summary{{Path: "one.flac", Title: "晨光 Z"}, {Path: "two.wav", Title: "晨光 B"}, {Path: "three.mp3", Title: "晨光 A"}, {Path: "four.wav", Title: "日落"}}); err != nil {
		t.Fatal(err)
	}
	check := func(q Query, drafts []int64, want ...int64) {
		t.Helper()
		q.Filter = "dirty"
		r, err := s.QueryWithDrafts(t.Context(), q, drafts)
		if err != nil || r.Counts.All != 4 || !slices.Equal(r.IDs.All(), want) {
			t.Fatalf("%+v: %v %v", q, r.IDs.All(), err)
		}
	}
	check(Query{}, nil)
	check(Query{Desc: true}, []int64{1, 4, 1, 50}, 4, 1)
	check(Query{Text: "晨", Sort: "title"}, []int64{1, 3, 4}, 3, 1)
	check(Query{Text: "晨", Sort: "title", Desc: true}, slices.Repeat([]int64{4, 1, 3}, 400), 1, 3)
}
