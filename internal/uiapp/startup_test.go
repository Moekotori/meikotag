package uiapp

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
)

func TestOpeningProgress(t *testing.T) {
	db, err := library.Open(filepath.Join(t.TempDir(), "start.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db, nil)
	tt := ui.NewTester(func() {
		a.c = ui.Current()
		ui.Show(a.loading.Get, a.openingView)
	}, 990, 640)
	defer tt.Close()
	defer a.shutdown()
	a.sort.Set("field/TRACKNUMBER")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	check := a.openingReporter(ctx, a.querySeq, "检查曲库", false)
	check(0, 0)
	check(25, 100)
	tt.Frame()
	if tt.HasText("检查曲库") {
		t.Fatal("flashed on a short query")
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("检查曲库") || !tt.HasText("25 / 100 首") || tt.HasText("改用添加顺序") {
		t.Fatal(tt.Texts())
	}
	order := a.openingReporter(ctx, a.querySeq, "按音轨号排序", true)
	order(0, 300)
	tt.Frame()
	if err := tt.Click("改用添加顺序"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if a.sort.Peek() != "" || a.desc.Peek() {
		t.Fatal("custom sort still active")
	}
	a.querySeq++
	order(300, 300)
	tt.Frame()
	if a.opening.Peek().done == 300 {
		t.Fatal("stale sort took over the new query")
	}
	cancel()
	a.loading.Set(false)
	tt.Frame()
	if tt.HasText("改用添加顺序") {
		t.Fatal("progress stayed on screen after opening")
	}
}
