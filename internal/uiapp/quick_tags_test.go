package uiapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAuditionQuickTagUndo(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	tt.Key(ui.Alt, ui.Key1)
	tt.Key(ui.Alt, ui.Key2)
	tt.Key(ui.Alt, ui.Key2)
	if !slices.Equal(a.current.Peek().values("MOOD"), []string{"轻快", "舒缓"}) || len(a.past) != 2 {
		t.Fatal(a.drafts, len(a.past), tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && len(a.current.Peek().values("MOOD")) == 1 })
	tt.Key(ui.Cmd|ui.Alt, ui.KeyT)
	tt.Advance(time.Second)
	if err := tt.Focus("Alt + 5 标签值"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("夜听")
	if err := tt.Focus("Alt + 6 标签值"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if err := tt.Click("保存快捷标签"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Advance(time.Second)
	a.prefs.writes.Wait()
	saved := loadChoices(a.db.Preference(choicesKey), nil).Quick
	if saved[4] != (quickTag{"TAGS", "夜听"}) || saved[5] != (quickTag{"TAGS", ""}) {
		t.Fatalf("saved shortcuts: %#v", saved)
	}
	for _, group := range a.keyHints() {
		for _, h := range group.rows {
			if h.keys == ui.ShortcutText(ui.Alt, ui.Key6) {
				t.Fatal("disabled shortcut still listed", h)
			}
		}
	}
	tt.Key(0, ui.KeyF6)
	tt.Key(0, ui.KeyF2)
	tt.Type("未提交")
	tt.Key(ui.Alt, ui.Key6)
	if a.organizer.Peek() != nil || a.submitCell == nil || len(a.current.Peek().values("TAGS")) != 0 {
		t.Fatal("disabled shortcut changed the editor")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Alt, ui.Key5)
	if !slices.Equal(a.current.Peek().values("TAGS"), []string{"夜听"}) {
		t.Fatal(a.drafts)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Errorf("untracked %.300s", issues)
	}
}
