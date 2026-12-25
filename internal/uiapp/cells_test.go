package uiapp

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPasteGridDraftUndo(t *testing.T) {
	file := tempWave(t)
	dir := filepath.Dir(file)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var grid strings.Builder
	grid.WriteString("作曲\t编曲\n")
	for i := 0; i < 12; i++ {
		if i > 0 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d.wav", i)), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Fprintf(&grid, "A%d\tB%d\n", i, i)
	}
	a, tt := newTestView(t, dir)
	eventually(t, tt, func() bool {
		return !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.ids.Peek().Len() == 12
	})
	tt.Key(ui.Cmd, ui.KeyA)
	a.c.Post(func() { a.c.Clipboard().SetText(grid.String()) })
	tt.Advance(time.Second)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	eventually(t, tt, func() bool { return a.organizer.Peek() != nil && !a.writing.Peek() })
	click := func(name string) {
		t.Helper()
		tt.Advance(time.Second)
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
	}
	click("预览粘贴")
	if a.plan.Peek() != nil || a.organizer.Peek() == nil {
		t.Fatal("13 rows accepted for 12 tracks")
	}
	click("按首行映射")
	click("全部跳过")
	g := a.organizer.Peek().grid
	if !g.skip[0].Peek() || !g.skip[1].Peek() {
		t.Fatal("columns not skipped")
	}
	click("全部启用")
	click("预览粘贴")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	p := a.plan.Peek()
	if len(p.rows) != 12 || ui.Untrack(p.selectedCount) != 12 {
		t.Fatal(tt.Texts())
	}
	for i, r := range p.rows {
		if r.proposal.Tags.First("COMPOSER") != fmt.Sprintf("A%d", i) || r.proposal.Tags.First("ARRANGER") != fmt.Sprintf("B%d", i) || r.original.ID != a.ids.Peek().At(i) {
			t.Fatal(i, r.original.ID, r.proposal)
		}
	}
	click("暂存所选")
	eventually(t, tt, func() bool { return a.plan.Peek() == nil && a.current.Peek() != nil })
	if len(a.drafts) != 12 || len(a.past) != 1 {
		t.Fatal("draft count", len(a.drafts))
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if len(a.drafts) != 0 {
		t.Fatal("undo", len(a.drafts))
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked: %.400s", issues)
	}
}
