package uiapp

import (
	"context"
	"path/filepath"
	"testing"

	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestLateQueueChange(t *testing.T) {
	path, j := sampleJob(t, 1)
	a, b := reviewOpen(t, path), reviewOpen(t, path)
	ctx := t.Context()
	if _, _, err := a.BeginEditing(); err != nil {
		t.Fatal(err)
	}
	batch, err := a.PrepareBatch(ctx, 1, j.targets.ids, j.encodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := a.WorkPage(ctx, batch.Started, 0, library.AnyState, "")
	if err != nil || len(rows) != 1 {
		t.Fatal(err, rows)
	}
	w := rows[0]
	if err = a.CheckWork(ctx, w.WorkItem); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(w.Track.Path)
	if err != nil {
		t.Fatal(err)
	}
	r.ID = w.ID
	reviewDraft(t, b, r, "saved while waiting for a provider")
	if err = a.CheckWork(ctx, w.WorkItem); err == nil {
		t.Fatal("late draft accepted")
	}
	if err = a.Remove(ctx, []int64{w.ID}); err != library.ErrEditChanged {
		t.Fatal("removal did not protect the other window's new draft", err)
	}
	if _, err := b.ReadDraft(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = b.PrepareBatch(ctx, 1, j.targets.ids, j.encodeOptions()); err != nil {
		t.Fatal(err)
	}
	if err = a.CheckWork(ctx, w.WorkItem); err == nil {
		t.Fatal("another window replaced this batch")
	}
}

// Exercise the actual cover limiter with a malformed URL (no HTTP request),
// then supply an in-memory fixture on the second attempt.
type partialArtwork struct {
	*simulatedCatalog
	scope string
	cover []byte
}

func (c *partialArtwork) ResolveBatch(ctx context.Context, list []match.Candidate, scope string, _ int, _ media.Record, _ bool) (match.Resolved, string) {
	c.scope = scope
	x := list[0]
	x.ArtURL = "://invalid"
	x.Tags = media.Tags{"ALBUM": {"Local fixture"}}
	got := c.Client.Resolve(ctx, x, scope)
	return match.Resolved{Candidate: got.Candidate, Cover: c.cover}, ""
}

type checkArtDuringSave struct {
	context.Context
	dir            string
	pool           chan struct{}
	held, released bool
}

func (c *checkArtDuringSave) Err() error {
	if files, _ := filepath.Glob(filepath.Join(c.dir, ".echo-tags-meikotag-*.wav")); len(files) > 0 {
		c.held = true
		if len(c.pool) != 1 {
			c.released = true
		}
	}
	return c.Context.Err()
}

func TestPartialRetryAndArtLifetime(t *testing.T) {
	db := reviewOpen(t, filepath.Join(t.TempDir(), "queue.sqlite"))
	r, err := media.Read(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Local song (Instrumental)"}, "ARTIST": {"Test artist"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	r = reviewIndex(t, db, r.Path)
	c := &partialArtwork{simulatedCatalog: &simulatedCatalog{Client: match.NewClient()}}
	a := &App{ctx: t.Context(), db: db, online: c}
	j := job{batchPanel: batchPanel{targets: sliceSet([]int64{r.ID}), scope: match.All}, source: webSource, backup: true, skipInstrumental: true, art: make(chan struct{}, 2)}
	batch, err := db.PrepareBatch(t.Context(), 1, j.targets.ids, j.encodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	for i, state := range []int{library.AnyState, library.Failed} {
		rows, err := db.WorkPage(t.Context(), batch.Started, 0, state, "")
		if err != nil || len(rows) != 1 || rows[0].InputChanged {
			t.Fatalf("attempt %d: %v %+v", i, err, rows)
		}
		j.item = rows[0].WorkItem
		ctx := &checkArtDuringSave{Context: t.Context(), dir: filepath.Dir(r.Path), pool: j.art}
		if i == 1 {
			c.cover = solidPreview(t, 64, 25)
		}
		out := a.doTask(ctx, task{j.item, rows[0].Track}, j)
		if !out.wrote || !ctx.held || ctx.released || len(j.art) != 0 || c.scope != match.TagsAndCover {
			t.Fatalf("attempt %d: %+v, held=%v early=%v remaining=%d scope=%s", i, out, ctx.held, ctx.released, len(j.art), c.scope)
		}
		if i == 0 {
			if out.result.State != library.Failed {
				t.Fatal("expected missing cover", out)
			}
			batch.Done, batch.Failed = 1, 1
			if err = db.Checkpoint(ctx, batch, state, []library.QueueResult{out.result}); err != nil {
				t.Fatal(err)
			}
		} else if out.result.State != library.Written {
			t.Fatal("retry", out)
		}
	}
	disk, err := media.Read(r.Path)
	if err != nil || disk.Album != "Local fixture" || !disk.HasCover || disk.HasLyrics {
		t.Fatal("unexpected contents", err, disk.Summary)
	}
}
