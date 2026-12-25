package uiapp

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/analysis"
	"meikotag/internal/media"
)

// Optional native-view captures use the same private fixtures as the
// interaction tests. No screen, live library or external service required.
func captureTagReview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MEIKOTAG_REVIEW_PREVIEW")
	if dir == "" {
		return
	}
	for _, v := range []struct {
		w, h  int
		label string
	}{{2560, 1440, "large"}, {990, 640, "small"}} {
		tt.Resize(float32(v.w), float32(v.h))
		tt.Advance(time.Second)
		f, err := os.Create(filepath.Join(dir, name+"-"+v.label+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
func TestShortcutTaggingReview(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	for _, entry := range []struct {
		key   ui.Key
		label string
	}{
		{ui.KeyA, "分组并查询"}, {ui.KeyF, "开始分析"}, {ui.KeyI, "筛选物理标签"},
		{ui.KeyR, "检查目录与关联"}, {ui.KeyD, "解析并校对"}, {ui.KeyB, "分析并预览"}, {ui.KeyL, "配对并查询歌词"},
	} {
		mods := ui.Cmd | ui.Alt
		if entry.key == ui.KeyD {
			mods = discModifiers()
		}
		tt.Key(mods, entry.key)
		tt.Advance(time.Second)
		if entry.key == ui.KeyI {
			eventually(t, tt, func() bool { _, ok := tt.Find(entry.label); return ok })
		}
		box, ok := tt.Find(entry.label)
		if !ok || box.X < 0 || box.Y < 0 || box.X+box.W > 990 || box.Y+box.H > 640 {
			t.Fatal(entry.label, box, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		if a.organizer.Peek() != nil || a.physical.Peek() != nil {
			t.Fatal("dialog remained open", entry.label)
		}
	}
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestArchiveActions(t *testing.T) {
	path := tempWave(t)
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	id := a.current.Peek().record.ID
	click := func(name string) {
		t.Helper()
		tt.Advance(time.Second)
		if e := tt.Click(name); e != nil {
			t.Fatal(name, e, tt.Texts())
		}
	}
	edit := func(title string) {
		tt.Advance(time.Second)
		if err := tt.Focus("编辑曲名"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(title)
		if a.current.Peek().track().Title != title {
			t.Fatal("unexpected draft")
		}
	}
	edit("已保存")
	click("保存当前歌曲")
	eventually(t, tt, func() bool {
		return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.current.Peek().receipt.Backup != ""
	})
	edit("归档中的草稿")
	for _, move := range []bool{false, true} {
		root := t.TempDir()
		w := &organizer{mode: archiveMode, ids: []int64{id}, archive: &archiveDisplay{root: root}, text: "Album/{文件名}"}
		a.c.Post(func() { a.organizer.Set(w) })
		mode, confirm := "复制", "开始复制"
		if move {
			mode, confirm = "移动", "备份并移动"
			click("移动并保留备份")
		}
		click("检查目录与关联")
		eventually(t, tt, func() bool { return !a.writing.Peek() && w.archive.rows != nil })
		if w.archive.move != move || !w.archive.plan.Ready() {
			t.Fatal(move, w.archive.rows, tt.Texts())
		}
		captureTagReview(t, tt, "archive-"+mode)
		out := filepath.Join(root, "Album", filepath.Base(path))
		click("执行" + mode + "…")
		if a.prompt.Peek() == nil {
			t.Fatal("missing confirmation")
		}
		click("取消")
		if _, e := os.Stat(out); !os.IsNotExist(e) {
			t.Fatal("wrote before confirmation", e)
		}
		click("执行" + mode + "…")
		click(confirm)
		eventually(t, tt, func() bool { return !a.writing.Peek() && !a.querying.Peek() && a.current.Peek() != nil })
		r, e := media.Read(out)
		if e != nil || r.Millis != 1000 || r.Title != "已保存" {
			t.Fatal(e, tt.Texts())
		}
		if move {
			eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().record.Path == out })
			current := a.current.Peek()
			if current.track().Title != "归档中的草稿" || current.receipt.Path != out || !a.dirty.PeekHas(id) {
				t.Fatal(current.track(), current.receipt, tt.Texts())
			}
			if before, err := media.Restore(current.receipt); err != nil || before.Title != "" || before.Millis != 1000 {
				t.Fatal("cannot restore previous audio", before.Title, err)
			}
			if _, e = os.Stat(path); !os.IsNotExist(e) {
				t.Fatal(e)
			}
		} else if _, e = os.Stat(path); e != nil || a.current.Peek().record.Path != path {
			t.Fatal("moved on copy", e)
		}
	}
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}

func TestTonePreview(t *testing.T) {
	path := tempWave(t)
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	id := a.current.Peek().record.ID
	req := &toneRequest{bpm: true, key: true, empty: true, decode: func(ctx context.Context, path string, b, k bool) (analysis.TrackFeatures, error) {
		return analysis.TrackFeatures{BPM: 140, Key: "C", TempoConfidence: .35, KeyConfidence: .87}, nil
	}}
	a.c.Post(func() { a.preparePlan(planOptions{mode: toneMode, ids: []int64{id}, tone: req}) })
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.plan.Peek() != nil })
	plan := a.plan.Peek()
	r := &plan.rows[0]
	if r.selected || r.caution == "" || r.proposal.Tags.First("BPM") != "140" {
		t.Fatal(r.caution, r.proposal)
	}
	captureTagReview(t, tt, "tempo")
	for _, step := range []struct{ name, want string }{{"半速", "70"}, {"倍速", "140"}, {"半速", "70"}} {
		tt.Advance(time.Second)
		if e := tt.Click(step.name); e != nil {
			t.Fatal(e, tt.Texts())
		}
		if r.caution != "" || !r.selected || r.proposal.Tags.First("BPM") != step.want {
			t.Fatal(step, r.caution, r.proposal)
		}
	}
	a.c.Post(func() { a.acceptPlan(plan) })
	eventually(t, tt, func() bool { return a.dirty.PeekHas(id) })
	if tags := a.drafts[id].patch.Tags; tags.First("BPM") != "70" || tags.First("INITIALKEY") != "C" {
		t.Fatal(tags)
	}
	if orig, e := media.Read(path); e != nil || orig.Tags.First("BPM") != "" {
		t.Fatal("unexpected write", e)
	}
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}
