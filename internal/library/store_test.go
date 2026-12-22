package library

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"meikotag/internal/media"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "曲库.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func TestCatalog(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	tracks := []media.Summary{{Path: "A.flac", Title: "風之歌", Artist: "Mio", Album: "朝", Format: "FLAC", HasCover: true}, {Path: "B.mp3", Title: "Wave Music", Artist: "Hikari", HasLyrics: true}}
	if err := s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	check := func(q Query, ids ...int64) Results {
		t.Helper()
		result, e := s.Query(ctx, q)
		if e != nil || !slices.Equal(result.IDs.All(), ids) {
			t.Fatalf("%+v: ids %v error %v", q, result.IDs, e)
		}
		return result
	}
	if c := check(Query{}, 1, 2).Counts; c != (Counts{2, 1, 1, 1, 0}) {
		t.Fatal(c)
	}
	check(Query{Text: "風"}, 1)
	check(Query{Text: "之歌 mio"}, 1)
	check(Query{Text: "sic", Filter: "tags"}, 2)
	tracks[0].Title = "晨"
	tracks[0].HasLyrics = true
	if e := s.Put(tracks[:1]); e != nil {
		t.Fatal(e)
	}
	check(Query{Text: "風"})
	check(Query{Text: "晨"}, 1)
	check(Query{Filter: "lyrics"})
	if e := s.Remove(ctx, []int64{1}); e != nil {
		t.Fatal(e)
	}
	check(Query{Text: "晨"})
	check(Query{}, 2)
}

func (o Order) storageBytes() int {
	n := cap(o.compact)*4 + cap(o.wide)*8
	if o.members != nil {
		n += cap(o.members.words)*8 + cap(o.members.rank)*4
	}
	return n
}
func TestMillion(t *testing.T) {
	if os.Getenv("MEIKOTAG_SCALE") != "1" {
		t.Skip("explicit scale smoke")
	}
	s := newStore(t)
	if !s.fts {
		t.Fatal("build with -tags sqlite_fts5")
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `
    WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<1000000)
    INSERT INTO tracks(path,size,modified,title,artist,album,format,ms,lyrics,cover)
    SELECT printf('D:/Music/%07d.flac',i),34000000,50,printf('列車%07d',i),'夏日','海岸','FLAC',200000,i%2,i%3!=0 FROM n;
    INSERT INTO names(rowid,words) SELECT id,'列 車 '||substr(title,3,1)||' '||substr(title,4,1)||' '||substr(title,5,1)||' '||substr(title,6,1)||' '||substr(title,7,1)||' '||substr(title,8,1)||' '||substr(title,9,1)||' xfieldx 夏 日 xfieldx 海 岸 xfieldx f l a c' FROM tracks;`)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture (SQL, 1M summaries + FTS) %v", time.Since(start))
	start = time.Now()
	results, err := s.Query(ctx, Query{})
	if err != nil || results.IDs.Len() != 1_000_000 {
		t.Fatal(err, results.IDs.Len())
	}
	t.Logf("full result range %v, %d bytes of ID arrays", time.Since(start), results.IDs.storageBytes())
	if results.IDs.step != 1 || results.IDs.Index(1_000_000) != 999_999 {
		t.Fatal("range expected")
	}
	start = time.Now()
	page, e := s.Page(ctx, results.IDs.Copy(999_904, results.IDs.Len()))
	if e != nil || len(page) != 96 || page[1_000_000].Title != "列車1000000" {
		t.Fatal(e, len(page))
	}
	t.Logf("last 96 rows %v", time.Since(start))
	for _, q := range []Query{{Text: "列車0999999"}, {Text: "0999999"}, {Filter: "lyrics"}} {
		start = time.Now()
		got, e := s.Query(ctx, q)
		if e != nil || got.IDs.Len() == 0 {
			t.Fatal(e, q)
		}
		if q.Filter == "" && !slices.Equal(got.IDs.All(), []int64{999999}) {
			t.Fatal("unexpected search results")
		}
		if q.Filter != "" && (got.IDs.Len() != 500000 || got.IDs.Index(1_000_000) != 499_999 || got.IDs.At(4096) != 8194 || got.IDs.storageBytes() > 200_000) {
			t.Fatal("filter count")
		}
		t.Log(fmt.Sprintf("query %+v → %d in %v, %d bytes of ID arrays", q, got.IDs.Len(), time.Since(start), got.IDs.storageBytes()))
	}
	start = time.Now()
	drafts, err := s.QueryWithDrafts(ctx, Query{Filter: "dirty", Sort: "title"}, []int64{999999, 3, 450000})
	if err != nil || !slices.Equal(drafts.IDs.All(), []int64{3, 450000, 999999}) {
		t.Fatal("draft query", err, drafts.IDs.Len())
	}
	t.Logf("three drafts sorted by title %v", time.Since(start))
	start = time.Now()
	job, e := s.PrepareBatch(ctx, results.IDs.Len(), results.IDs.Range(0, results.IDs.Len()), "{}")
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("paged staging for 1M files %v", time.Since(start))
	start = time.Now()
	head, e := s.WorkPage(ctx, job.Started, 0, AnyState, "test")
	if e != nil || len(head) != 128 || head[0].ID != 1 {
		t.Fatal(e, len(head))
	}
	tail, e := s.WorkPage(ctx, job.Started, 999_904, AnyState, "test")
	if e != nil || len(tail) != 96 || tail[95].ID != 1000000 {
		t.Fatal(e, len(tail))
	}
	job.Done, job.Written = 1, 1
	if e = s.Checkpoint(ctx, job, AnyState, []QueueResult{{Seq: head[2].Seq, Outcome: Outcome{ID: head[2].ID, State: Written}}}); e != nil {
		t.Fatal(e)
	}
	resumed, e := s.WorkPage(ctx, job.Started, 0, AnyState, "test")
	if e != nil || len(resumed) != 128 || resumed[2].ID != 4 || resumed[0].ID != 1 {
		t.Fatal("out-of-order resume", e)
	}
	t.Logf("head, tail, checkpoint and resume %v", time.Since(start))
}
