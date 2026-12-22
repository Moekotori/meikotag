package uiapp

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestOrganizeClipboardWorkflow(t *testing.T) {
	file := tempWave(t)
	dir := filepath.Dir(file)
	one, two := filepath.Join(dir, "01.wav"), filepath.Join(dir, "02.wav")
	raw, _ := os.ReadFile(file)
	if err := os.Rename(file, one); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, dir)
	eventually(t, tt, func() bool {
		return !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.ids.Peek().Len() == 2
	})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyI)
	tt.Advance(time.Second)
	if err := tt.Focus("曲目表原文"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Type("DISC 1\n01. 夏風 - 海岸線\n02. Mel - Birdsong")
	if err := tt.Click("识别并预览"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.plan.Peek() != nil })
	tt.Advance(time.Second)
	p := a.plan.Peek()
	if len(p.rows) != 2 || ui.Untrack(p.selectedCount) != 2 {
		t.Fatal(p.rows, tt.Texts())
	}
	if _, ok := tt.Find("保留修改 艺术家"); !ok {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("保留修改 艺术家"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if output := os.Getenv("MEIKOTAG_ORGANIZE_PREVIEW"); output != "" {
		tt.Resize(1600, 900)
		tt.SetScale(1.6)
		tt.Advance(time.Second)
		f, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if err := tt.Click("暂存所选"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.plan.Peek() == nil && a.current.Peek() != nil })
	if len(a.drafts) != 2 || len(a.past) != 1 {
		t.Fatal(a.drafts)
	}
	if a.drafts[p.rows[0].original.ID].patch.Tags.First("ARTIST") != "" || a.drafts[p.rows[1].original.ID].patch.Tags.First("ARTIST") == "" {
		t.Fatal("field checkbox")
	}
	if r, err := media.Read(one); err != nil || r.Title != "" {
		t.Fatal("premature save", err)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(a.drafts) != 0 {
		t.Fatal("undo", a.drafts)
	}
	tt.Key(ui.Cmd, ui.KeyY)
	eventually(t, tt, func() bool { return a.current.Peek() != nil })
	if len(a.drafts) != 2 {
		t.Fatal("redo", a.drafts)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	tt.Advance(time.Second)
	if err := tt.Click("预览差异"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	tt.Advance(time.Second)
	if err := tt.Click("勾选文件 02.wav"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("写入所选"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return a.report.Peek() != nil })
	if len(a.drafts) != 1 || a.report.Peek().Written != 1 {
		t.Fatal(a.report.Peek(), len(a.drafts))
	}
	if r, err := media.Read(one); err != nil || r.Title != "海岸線" {
		t.Fatal(r.Title, err)
	}
	if r, err := media.Read(two); err != nil || r.Title != "" {
		t.Fatal(r.Title, err)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.400s", issues)
	}
}

func TestTableCellAndHistory(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return !a.scanning.Peek() && a.current.Peek() != nil && tt.HasText("private-wave") })
	tt.Advance(time.Second)
	rec, ok := tt.Find("曲目列表")
	if !ok {
		t.Fatal("list")
	}
	xy := ui.Point{X: rec.X + 138, Y: rec.Y + 20}
	tt.ClickCount(xy, 2)
	tt.Frame()
	if _, ok := tt.Find("列表编辑曲名"); !ok {
		t.Fatal("double click", tt.Texts())
	}
	tt.Type("skip")
	tt.Key(0, ui.KeyEscape)
	if len(a.drafts) != 0 {
		t.Fatal("cancel")
	}
	tt.ClickCount(xy, 2)
	tt.Frame()
	tt.Type("海面")
	tt.Key(0, ui.KeyEnter)
	if a.current.Peek().track().Title != "海面" || len(a.past) != 1 {
		t.Fatal(a.current.Peek().track().Title, a.past)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(a.drafts) != 0 {
		t.Fatal("undo")
	}
	eventually(t, tt, func() bool { return a.current.Peek() != nil })
	a.c.Post(func() {
		e := a.current.Peek()
		a.set(e, "TITLE", []string{"风"})
		a.set(e, "TITLE", nil)
	})
	tt.Frame()
	if len(a.past) != 0 || len(a.drafts) != 0 {
		t.Fatal("typing then erasing produced an empty undo step")
	}
}

func TestOrganizeRenameThenRestore(t *testing.T) {
	file := tempWave(t)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	stem := strings.TrimSuffix(file, filepath.Ext(file))
	line := "[00:01]夜航"
	playlist := filepath.Join(filepath.Dir(file), "夜间歌单.m3u8")
	if err := os.WriteFile(playlist, []byte("#EXTM3U\r\n"+filepath.Base(file)+"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".lrc", ".zh-Hans.lrc", ".wav.word.ttml"} {
		if err := os.WriteFile(stem+suffix, []byte(line), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil })
	id := a.current.Peek().record.ID
	a.c.Post(func() {
		a.backup.Set(true)
		a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"夜航"}, "TRACKNUMBER": {"3"}}})
		a.save()
	})
	tt.Frame()
	eventually(t, tt, func() bool {
		return !a.writing.Peek() && a.current.Peek() != nil && a.current.Peek().receipt.Backup != ""
	})
	pattern, err := organize.Compile("{音轨号:02} - {曲名}", false)
	if err != nil {
		t.Fatal(err)
	}
	a.c.Post(func() { a.preparePlan(planOptions{mode: renameMode, ids: []int64{id}, pattern: pattern}) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	tt.Advance(time.Second)
	dest := filepath.Join(filepath.Dir(file), "03 - 夜航.wav")
	if row := a.plan.Peek().rows[0]; row.rename.To != dest || !row.selected {
		t.Fatal(row.rename.To, row.problem)
	}
	if !tt.HasText("夜间歌单.m3u8") || !tt.HasText("→  03 - 夜航.zh-Hans.lrc") {
		t.Fatal("missing rename preview", tt.Texts())
	}
	if output := os.Getenv("MEIKOTAG_LINKED_PREVIEW"); output != "" {
		tt.Resize(1600, 900)
		tt.SetScale(1.6)
		tt.Advance(time.Second)
		f, e := os.Create(output)
		if e != nil {
			t.Fatal(e)
		}
		if e = png.Encode(f, tt.Image()); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
	if err := tt.Click("确认重命名"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	eventually(t, tt, func() bool { return a.report.Peek() != nil && a.current.Peek() != nil })
	e := a.current.Peek()
	if a.report.Peek().Written != 1 || e.record.ID != id || e.record.Path != dest || e.receipt.Path != dest {
		t.Fatal(a.report.Peek(), e.record.Path, e.receipt)
	}
	if got, err := os.ReadFile(playlist); err != nil || string(got) != "#EXTM3U\r\n03 - 夜航.wav\r\n" {
		t.Fatal(string(got), err)
	}
	for _, suffix := range []string{".lrc", ".zh-Hans.lrc", ".wav.word.ttml"} {
		if got, err := os.ReadFile(strings.TrimSuffix(dest, ".wav") + suffix); err != nil || string(got) != line {
			t.Fatal(suffix, err)
		}
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.400s", issues)
	}
	a.c.Post(func() {
		a.report.Set(nil)
		a.undo(id, e.receipt)
	})
	tt.Frame()
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.current.Peek() != nil })
	if data, err := os.ReadFile(dest); err != nil || !bytes.Equal(data, raw) {
		t.Fatal("restored bytes differ", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("restore should keep the new path", err)
	}
}

func TestSourceMix(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	var p *matchPanel
	a.c.Post(func() {
		p = previewMatch(a, match.All)
		d := match.Resolved{Candidate: match.Candidate{Source: match.QQ, ID: "b", Translation: "[00:01]译文"}}
		p.chooseField(&d, d.ForTrack(match.All, p.track(), false), "LYRICS:TRANSLATION", true)
		p.manual = true
		a.selectDefaults(p)
		p.detail.Set(&d)
		a.acceptOnline(p, false)
	})
	tt.Frame()
	tags := a.current.Peek().track().Tags
	if tags.First("TITLE") != "海岸線" || tags.First("LYRICS") == "" || tags.First("LYRICS:TRANSLATION") != "[00:01]译文" || len(a.past) != 1 {
		t.Fatal(tags, a.past)
	}
}

func TestOrganizeCompactDialogs(t *testing.T) {
	file := tempWave(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "cover.png"), Logo(), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek().externalArt()
	})
	e := a.current.Peek()
	if e.track().HasCover || len(e.art()) > 0 || len(a.drafts) != 0 {
		t.Fatal("folder preview leaked into tags")
	}
	for _, test := range []struct{ mode, control string }{
		{folderMode, "识别并预览"}, {pasteMode, "识别并预览"}, {numberMode, "识别并预览"}, {renameMode, "识别并预览"}, {extractMode, "识别并预览"}, {albumMode, "整专配对"}, {exportMode, "选择目录并导出"},
	} {
		a.c.Post(func() { a.organize(test.mode) })
		tt.Frame()
		tt.Advance(time.Second)
		box, ok := tt.Find(test.control)
		if !ok || box.Y+box.H > 640 || box.X+box.W > 990 {
			t.Fatalf("%s footer clipped (%+v) %v", test.mode, box, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
	}
	a.c.Post(func() { a.batchMatch(match.All) })
	tt.Frame()
	tt.Advance(time.Second)
	if box, ok := tt.Find("预览差异"); !ok || box.Y+box.H > 640 {
		t.Fatal("batch footer", box, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	a.c.Post(func() { a.preparePlan(planOptions{mode: folderMode, ids: []int64{e.record.ID}, empty: true}) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	tt.Advance(time.Second)
	if err := tt.Click("暂存所选"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return a.current.Peek() != nil })
	if !a.current.Peek().track().HasCover || a.current.Peek().externalArt() {
		t.Fatal("no staged cover")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.400s", issues)
	}
}
