package uiapp

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestEchoCompletion(t *testing.T) {
	for _, n := range []int{1, 2} {
		db, err := library.Open(filepath.Join(t.TempDir(), "index.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		other, first, second := tempWave(t), tempWave(t), tempWave(t)
		if _, err = db.Scan(t.Context(), []string{other, first}, nil); err != nil {
			t.Fatal(err)
		}
		paths := []string{first, second}[:n]
		if runtime.GOOS == "windows" {
			paths = append(paths, "\\\\?\\"+first)
		}
		app := New(db, paths)
		app.online = rhythmClient{}
		receipts, err := os.CreateTemp(t.TempDir(), "saved")
		if err != nil {
			t.Fatal(err)
		}
		app.CompleteEchoSelection(nil, receipts)
		tt := ui.NewTester(app.View, 1490, 948)
		eventually(t, tt, func() bool { return app.popMatch.Peek() != nil || app.batch.Peek() != nil })
		if app.ids.Peek().Len() != n || app.writing.Peek() {
			t.Fatal("incorrect selection or unsolicited write")
		}
		if n == 1 {
			if p := app.popMatch.Peek(); p == nil || p.track().Path != first || p.scope.Peek() != match.All {
				t.Fatal("single match")
			}
		} else {
			p := app.batch.Peek()
			if p == nil || p.targets.n != 2 || p.scope != match.All {
				t.Fatal("batch scope")
			}
			for id := range p.targets.ids {
				song, err := db.Track(id)
				if err != nil || song.Path != first && song.Path != second {
					t.Fatal(song, err)
				}
			}
		}
		stats, _, err := db.Statistics(t.Context())
		if err != nil || stats.All != n+1 {
			t.Fatal("duplicate file in index", stats, err)
		}
		app.notifyEchoSaved(other)
		if offset, _ := receipts.Seek(0, 1); offset != 0 {
			t.Fatal("unsolicited receipt")
		}
		if n == 1 {
			app.popMatch.Set(nil)
			app.apply(app.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"单首"}}})
			app.save()
			eventually(t, tt, func() bool { return !app.writing.Peek() && app.dirty.PeekLen() == 0 })
		} else {
			targets := app.batch.Peek().targets
			app.batch.Set(nil)
			app.runJob(job{batchPanel: batchPanel{targets: targets}, values: media.Tags{"ALBUM": {"整专保存"}}, backup: true})
			eventually(t, tt, func() bool { return !app.writing.Peek() && app.report.Peek() != nil })
		}
		receipts.Close()
		data, err := os.ReadFile(receipts.Name())
		if err != nil || strings.Count(string(data), "ECHO-SAVED ") != n {
			t.Fatalf("save receipts %q %v", data, err)
		}
		tt.Close()
		db.Close()
	}
}

func TestEchoCompletionRejectsPartialSelection(t *testing.T) {
	db, err := library.Open(filepath.Join(t.TempDir(), "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := tempWave(t)
	for _, bad := range []string{filepath.Dir(path), path + ".missing.wav", "relative.mp3"} {
		if _, _, _, err = db.OpenEchoSelection(t.Context(), []string{path, bad}, nil); err == nil {
			t.Fatal(bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, err = db.OpenEchoSelection(ctx, []string{path}, nil); err != context.Canceled {
		t.Fatal(err)
	}
}
