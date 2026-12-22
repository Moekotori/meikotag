package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
