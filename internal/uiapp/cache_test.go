package uiapp

import (
	"context"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

func TestAlbumImagesAreShared(t *testing.T) {
	var cache albumImages
	data := Logo()
	var out [8]*ui.Bitmap
	var wg sync.WaitGroup
	for i := range out {
		wg.Go(func() { out[i] = cache.decode(t.Context(), data, 96, 2) })
	}
	wg.Wait()
	for _, img := range out {
		if img == nil || img != out[0] {
			t.Fatal("redundant album decode")
		}
	}
	if other := cache.decode(t.Context(), data, 128, 2); other == nil || other == out[0] {
		t.Fatal("mixed thumbnail dimensions")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if cache.decode(cancelled, data, 96, 2) != nil {
		t.Fatal("stale request returned a thumbnail")
	}
	for i := range 4 {
		cache.decode(t.Context(), []byte{byte(i)}, 96, 2)
	}
	if len(cache.images) != 2 {
		t.Fatal("unbounded thumbnail store")
	}
}

func TestCoverDecodeDoesNotBlockEditing(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	original, err := media.Read(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	one, _, err := media.Save(t.Context(), original, media.Patch{Tags: media.Tags{"TITLE": {"first song"}}, ChangeCover: true, Cover: Logo()}, false)
	if err != nil {
		t.Fatal(err)
	}
	two, err := media.Read(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	if err = a.db.Put([]media.Summary{one.Summary, two.Summary}); err != nil {
		t.Fatal(err)
	}
	// Block the decoder, as a large image would, without a timing race.
	a.thumbs.activeSlot <- struct{}{}
	a.c.Post(func() { a.refresh(0, true) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil })
	first := a.current.Peek()
	if first.record.Title != "first song" || first.cover.Peek() != nil {
		t.Fatal("editor waited for artwork")
	}
	a.c.Post(func() {
		a.set(first, "TITLE", []string{"edited"})
		a.active.Set(a.ids.Peek().At(1))
	})
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek() != first })
	second := a.current.Peek()
	a.c.Post(func() {
		a.apply(second, media.Patch{ChangeCover: true, Cover: Logo()})
		a.apply(second, media.Patch{ChangeCover: true})
	})
	tt.Frame()
	<-a.thumbs.activeSlot
	a.c.Post(func() { a.active.Set(first.record.ID) })
	eventually(t, tt, func() bool {
		e := a.current.Peek()
		return e != nil && e.record.ID == first.record.ID && e.cover.Peek() != nil
	})
	if second.cover.Peek() != nil || len(second.art()) != 0 || a.current.Peek().track().Title != "edited" {
		t.Fatal("a stale result replaced another track's cover or lost the title draft")
	}
}
