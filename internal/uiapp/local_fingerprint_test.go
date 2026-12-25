package uiapp

import (
	"context"
	"math/rand/v2"
	"meikotag/internal/library"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalPrintReview(t *testing.T) {
	a, tt := newTestView(t, tempWave(t), tempWave(t))
	tt.Resize(990, 640)
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() && a.ids.Peek().Len() == 2
	})
	v := &collectionView{opts: collectionOptions{mode: localPrintMode, seed: a.active.Peek(), allLibrary: true, extract: func(context.Context, string) ([]uint32, error) {
		rng := rand.New(rand.NewPCG(1, 9))
		x := make([]uint32, 124)
		for i := range x {
			x[i] = rng.Uint32()
		}
		return x, nil
	}}}
	a.c.Post(func() { a.showCollection(v) })
	tt.Advance(time.Second)
	if e := tt.Click("开始分析"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	eventually(t, tt, func() bool { _, ok := tt.Find("选中这两首"); return ok })
	if _, ok := tt.Find("预览这一对"); ok || len(v.report.findings) != 1 {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "local-print")
	tt.Advance(time.Second)
	if e := tt.Click("选中这两首"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	eventually(t, tt, func() bool { return a.work.scope.Peek() != nil && !a.querying.Peek() && a.ids.Peek().Len() == 2 })
	if a.dirty.Len() != 0 || len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestOfflineFingerprintCache(t *testing.T) {
	dir := t.TempDir()
	db, e := library.Open(filepath.Join(dir, "prints.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	paths := []string{tempWave(t), tempWave(t), tempWave(t)}
	if root := os.Getenv("MEIKOTAG_TEST_PRINTS"); root != "" {
		paths = []string{filepath.Join(root, "x.mp3"), filepath.Join(root, "x.opus"), filepath.Join(root, "x.flac"), filepath.Join(root, "y.flac")}
	}
	if p, e := db.Scan(t.Context(), paths, nil); e != nil || p.Stored != len(paths) {
		t.Fatal(p, e)
	}
	q, e := db.Query(t.Context(), library.Query{Filter: "all"})
	if e != nil {
		t.Fatal(e)
	}
	ids := q.IDs.All()
	if len(ids) != len(paths) {
		t.Fatal(ids)
	}
	var seed int64
	for _, id := range ids {
		if tr, e := db.Track(id); e == nil && tr.Path == paths[0] {
			seed = id
		}
	}
	if seed == 0 {
		t.Fatal("seed")
	}
	opt := collectionOptions{mode: localPrintMode, seed: seed, allLibrary: true}
	if len(paths) == 3 {
		opt.extract = func(_ context.Context, p string) ([]uint32, error) {
			rng := rand.New(rand.NewPCG(1, 9))
			x := make([]uint32, 124)
			for i := range x {
				x[i] = rng.Uint32()
			}
			if p == paths[1] {
				return x[3:], nil
			}
			return x, nil
		}
	}
	for i := 0; i < 2; i++ {
		r, e := scanCollection(t.Context(), db, library.NewFieldReader(), opt, sliceSet(ids), func(string, int) {})
		if e != nil || r.cached != i*len(paths) || len(r.findings) != 2 {
			t.Fatal(i, r, e)
		}
		t.Log(r.cached, r.findings)
		opt.seed = 0
		opt.extract = func(context.Context, string) ([]uint32, error) { t.Fatal("cache miss"); return nil, nil }
	}
	s, _ := db.Track(ids[0])
	s.Modified++
	if words, e := db.CachedPrint(t.Context(), s); e != nil || words != nil {
		t.Fatal("stale cached entry", e)
	}
}
