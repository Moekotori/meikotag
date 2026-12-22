package uiapp

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func albumWorkbench(t *testing.T, n int) (*App, *ui.Tester) {
	t.Helper()
	file := tempWave(t)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var image []byte
	if os.Getenv("MEIKOTAG_WORKBENCH") != "" || n == 1 {
		input, err := assets.ReadFile("assets/sleeve.webp")
		if err != nil {
			t.Fatal(err)
		}
		image, err = artwork.Adjust(t.Context(), input, artwork.Adjustments{Format: "jpeg", Longest: 600}, media.MaxCover)
		if err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"夏日序曲", "海岸线", "午后电车", "白帆", "雨后放晴", "远方来信", "逆光", "落日余晖", "潮声与月", "归途"}
	for i := range n {
		path := filepath.Join(dir, fmt.Sprintf("%02d %s.wav", i+1, names[i]))
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		r, err := media.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		tags := media.Tags{"TITLE": {names[i]}, "ARTIST": {"夏野"}, "ALBUM": {"海边的夏天"}, "TRACKNUMBER": {fmt.Sprint(i + 1)}, "TRACKTOTAL": {fmt.Sprint(n)}, "DISCNUMBER": {"1"}, "LABEL": {"晴空唱片"}, "GENRE": {"Indie Pop / City Pop / Indie Pop"}, "DATE": {"2026"}}
		if i == n-1 {
			delete(tags, "LABEL")
		}
		p := media.Patch{Tags: tags}
		if len(image) > 0 {
			p = media.PictureList{{Kind: 3, Data: image, Description: "夏日封面"}, {Kind: 4, Data: image, Description: "封底"}}.Patch()
			p.Tags = tags
		}
		if _, _, err = media.Save(t.Context(), r, p, false); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, dir)
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == n && a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek()
	})
	if os.Getenv("MEIKOTAG_WORKBENCH") != "" {
		tt.Resize(1600, 900)
		tt.SetScale(1.6)
		eventually(t, tt, func() bool { return a.current.Peek().cover.Peek() != nil })
	}
	return a, tt
}

func captureWorkbench(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MEIKOTAG_WORKBENCH")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 13, Y: 10})
	tt.Advance(4 * time.Second)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func textSeen(tt *ui.Tester, want string) bool {
	for _, text := range tt.Texts() {
		if strings.Contains(text, want) {
			return true
		}
	}
	return false
}

func TestWorkbenchFlow(t *testing.T) {
	n := 3
	if os.Getenv("MEIKOTAG_WORKBENCH") != "" {
		n = 10
	}
	a, tt := albumWorkbench(t, n)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "01-columns")
	clickControl(t, tt, "应用布局")
	eventually(t, tt, func() bool { return a.work.columns.Peek() != nil && tt.HasText("按碟号和音轨排序") })
	clickControl(t, tt, "按碟号和音轨排序")
	eventually(t, tt, func() bool {
		return !a.querying.Peek() && a.sort.Peek() == "field/TRACKNUMBER" && tt.HasText("海岸线")
	})
	captureWorkbench(t, tt, "02-library")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Advance(time.Second)
	clickControl(t, tt, "添加条件")
	eventually(t, tt, func() bool { return textSeen(tt, "首符合条件") })
	captureWorkbench(t, tt, "03-filter")
	if n > 6 {
		clickControl(t, tt, "下一组示例")
		eventually(t, tt, func() bool { return textSeen(tt, "第 7–10 首中，4 首符合条件") })
		clickControl(t, tt, "上一组示例")
		eventually(t, tt, func() bool { return textSeen(tt, "第 1–6 首中，6 首符合条件") })
	}
	clickControl(t, tt, "筛选曲目")
	eventually(t, tt, func() bool { return a.work.scope.Peek() != nil && !a.querying.Peek() && !a.writing.Peek() })
	if a.ids.Peek().Len() != n {
		t.Fatal(a.ids.Peek().Len())
	}
	captureWorkbench(t, tt, "04-results")
	clickControl(t, tt, "对筛选结果应用规则")
	tt.Advance(time.Second)
	eventually(t, tt, func() bool { return textSeen(tt, "首有变化") })
	captureWorkbench(t, tt, "05-rules")
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	if ui.Untrack(a.plan.Peek().selectedCount) != n {
		t.Fatal("whole album not ready", tt.Texts())
	}
	captureWorkbench(t, tt, "06-review")
	clickControl(t, tt, "返回调整")
	eventually(t, tt, func() bool { return a.work.dialog.Peek() != nil && a.plan.Peek() == nil })
	tt.Advance(time.Second)
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	clickControl(t, tt, "暂存所选")
	eventually(t, tt, func() bool { return len(a.drafts) == n && a.current.Peek() != nil && a.plan.Peek() == nil })
	if len(a.past) != 1 {
		t.Fatal("undo needs a single step")
	}
	r := a.current.Peek().record
	disk, err := media.Read(r.Path)
	if err != nil || len(disk.Tags["ALBUMARTIST"]) != 0 {
		t.Fatal("premature write", err)
	}
	captureWorkbench(t, tt, "07-drafts")
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return len(a.drafts) == 0 && a.current.Peek() != nil })
	a.c.Post(a.batchEdit)
	eventually(t, tt, func() bool { return textSeen(tt, "同值 · 1 空") })
	captureWorkbench(t, tt, "08-common")
	clickControl(t, tt, fmt.Sprintf("%d 同值 · 1 空", n-1))
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	if ui.Untrack(a.plan.Peek().selectedCount) != 1 {
		t.Fatal("should only fill the missing label", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.SetScale(1)
	tt.Resize(940, 580)
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "09-compact")
}

func TestWorkbenchArtwork(t *testing.T) {
	a, tt := albumWorkbench(t, 1)
	tt.Advance(time.Second)
	clickControl(t, tt, "封面")
	tt.Advance(time.Second)
	clickControl(t, tt, "调整图片")
	eventually(t, tt, func() bool { return textSeen(tt, "保留原图") })
	captureWorkbench(t, tt, "10-image")
	if err := tt.Focus("封面最长边"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("256")
	eventually(t, tt, func() bool { return textSeen(tt, "256") && textSeen(tt, "JPEG") && !textSeen(tt, "保留原图") })
	captureWorkbench(t, tt, "11-adjusted")
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil })
	if ui.Untrack(a.plan.Peek().selectedCount) != 1 {
		t.Fatal(tt.Texts())
	}
	eventually(t, tt, func() bool { _, ok := tt.Find("封面调整前后对比"); return ok })
	captureWorkbench(t, tt, "12-image-diff")
	clickControl(t, tt, "暂存所选")
	eventually(t, tt, func() bool { return len(a.drafts) == 1 && a.current.Peek() != nil })
	tt.Advance(time.Second)
	clickControl(t, tt, "管理多图")
	eventually(t, tt, func() bool { return textSeen(tt, "共 2 张") })
	tt.Advance(time.Second)
	clickControl(t, tt, "第 2 张图片")
	clickControl(t, tt, "上移图片")
	if err := tt.Focus("图片描述"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("曲目表")
	eventually(t, tt, func() bool { _, ok := tt.Find("所选图片预览"); return ok })
	tt.Advance(time.Second)
	captureWorkbench(t, tt, "13-gallery")
	clickControl(t, tt, "暂存图片")
	eventually(t, tt, func() bool { return a.work.pictures.Peek() == nil })
	d := a.drafts[a.active.Peek()]
	if len(d.patch.Pictures) != 2 || d.patch.Pictures[0].Description != "曲目表" || d.patch.Pictures[1].Kind != 3 {
		t.Fatal("missing art draft")
	}
	_, cfg, err := media.CoverInfo(d.patch.Cover)
	if err != nil || max(cfg.Width, cfg.Height) != 256 {
		t.Fatal(err, cfg)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().patch.Pictures == nil })
	if !a.current.Peek().patch.ChangeCover {
		t.Fatal("lost earlier cover draft")
	}
}
func TestWorkbenchSkipInstrumental(t *testing.T) {
	a := &App{}
	for _, source := range []string{fileSource, webSource, echoSource} {
		j := job{batchPanel: batchPanel{scope: match.OnlyLyrics}, source: source, skipInstrumental: true}
		r := media.Record{Summary: media.Summary{Title: "雨中 (Off Vocal)"}}
		patch, msg, err := a.batchPatch(t.Context(), r, j)
		if err != nil || !patch.Empty() || !strings.Contains(msg, "跳过伴奏") {
			t.Fatal(err, msg)
		}
	}
}
func TestWorkbenchPresets(t *testing.T) {
	w := newWorkbench("")
	w.config.Columns = albumColumns()
	for _, mode := range []string{actionsMode, filtersMode, columnsMode} {
		w.config.Saved = append(w.config.Saved, builtins(mode)...)
	}
	restored := newWorkbench(w.encode())
	if len(w.config.Saved) != len(restored.config.Saved) || !slices.Equal(w.config.Columns, restored.columns.Peek().keys) {
		t.Fatal("failed to restore profiles", restored.config)
	}
}
