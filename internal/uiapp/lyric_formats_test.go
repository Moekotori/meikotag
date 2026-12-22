package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

func TestLyricFormatMenus(t *testing.T) {
	name := filepath.Join(t.TempDir(), "独立.lys")
	if e := os.WriteFile(name, []byte("[1]夏(200,300)天(500,300)"), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, name)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("独立.lys") })
	if c := a.studio.Peek().selected(); c.Text != "夏天" || len(c.Words) != 2 {
		t.Fatal(c)
	}
	if e := tt.Click("导出"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	for _, group := range []struct {
		name  string
		items []string
	}{
		{"逐字与多轨", []string{"KSC", "SPL", "LQE"}},
		{"更多字幕", []string{"ASS", "MicroDVD", "SAMI", "YTT"}},
		{"歌词文档与标签", []string{"Lyrics JSON", "Lyrics YAML", "LAB"}},
	} {
		if e := tt.Hover(group.name); e != nil {
			t.Fatal(group.name, e)
		}
		tt.Advance(time.Second)
		for _, item := range group.items {
			if !tt.HasText(item) {
				t.Fatalf("missing %s menu entry under %s", item, group.name)
			}
		}
	}
}

func TestBatchLyricPicker(t *testing.T) {
	path := tempWave(t)
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{lyrics.Main: {"[00:00.100]风"}, lyrics.Trans: {"[00:00.100]wind"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.c.Post(func() { a.organize(exportMode) })
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("原始分轨") {
		t.Fatal("missing default")
	}
	for _, label := range []string{"歌词导出格式", "TTML"} {
		if err = tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Advance(time.Second)
	}
	if !tt.HasText("TTML") {
		t.Fatal("selection not retained")
	}
	if box, ok := tt.Find("选择目录并导出"); !ok || box.Y+box.H > 640 {
		t.Fatal("footer clipped", box)
	}
	dir := t.TempDir()
	name, wrote, err := a.process(t.Context(), r.Summary, job{output: dir, exportFormat: "TTML"})
	if err != nil || !wrote {
		t.Fatal(name, err)
	}
	doc, err := lyrics.Open(filepath.Join(dir, name), "")
	cues := lyrics.PreviewCues(doc.Text, "")
	if err != nil || len(cues) != 1 || cues[0].Translation != "wind" || cues[0].Start != 100 {
		t.Fatal(err, cues)
	}
	if stamp, err := media.FileStamp(path); err != nil || stamp != r.Stamp {
		t.Fatal("audio changed", stamp, err)
	}
}
