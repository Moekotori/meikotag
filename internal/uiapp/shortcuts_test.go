package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestShortcutCellSave(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	tt.Key(0, ui.KeyF6)
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if !tt.Focused("列表编辑曲名") {
		t.Fatal("F2 did not focus the title")
	}
	tt.Type("潮声")
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("列表编辑艺术家") || a.current.Peek().track().Title != "潮声" {
		t.Fatal("Tab did not stage the title and move to artist")
	}
	tt.Type("未确认")
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("曲目列表") || a.current.Peek().track().Artist != "" {
		t.Fatal("Escape should cancel only the active cell")
	}
	tt.Key(ui.Cmd, ui.KeyD)
	if !tt.HasExactText("还原 曲名") {
		t.Fatal("missing draft review")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyF6)
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	tt.Type("海岸线")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	if a.batch.Peek() == nil || !a.batch.Peek().drafts || a.current.Peek().track().Title != "海岸线" {
		t.Fatal("save all missed the active cell")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.plan.Peek() == nil || a.writing.Peek() || a.dirty.PeekLen() != 1 {
		t.Fatal("preview shortcut must never confirm a write")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyF6)
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	tt.Type("夏日")
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.current.Peek() != nil && a.dirty.PeekLen() == 0 })
	if r, err := media.Read(file); err != nil || r.Title != "夏日" || r.Artist != "" {
		t.Fatal(r.Title, r.Artist, err)
	}
}

func TestShortcutMatch(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	a.online = titleOnlyClient{}
	a.c.Post(func() { previewMatch(a, match.All) })
	tt.Frame()
	p := a.popMatch.Peek()
	before := p.selected.Peek()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(ui.Alt, ui.KeyDown)
	if !tt.Focused("搜索曲名") || p.selected.Peek() == before || !p.manual {
		t.Fatal("match keyboard navigation")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.popMatch.Peek() != p {
		t.Fatal("applied while candidate was loading")
	}
	eventually(t, tt, func() bool { return p.detail.Peek() != nil })
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.popMatch.Peek() != p || a.dirty.PeekLen() != 0 {
		t.Fatal("shortcut should not accept an unchecked alternative")
	}
	clickControl(t, tt, "应用 曲名")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.popMatch.Peek() != nil || a.dirty.PeekLen() != 1 || a.writing.Peek() {
		t.Fatal("expected one draft")
	}
}

func TestShortcutListAndDialogs(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	tt.Key(ui.Cmd, ui.KeyB)
	if !tt.Focused("曲目列表") || !a.multi.Peek() || a.batch.Peek() != nil {
		t.Fatal("empty batch should request selection")
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(ui.Shift, ui.KeyDown)
	tt.Key(ui.Shift, ui.KeyDown)
	if len(a.selectedIDs()) != 3 {
		t.Fatal("extend", a.selectedIDs())
	}
	tt.Key(ui.Shift, ui.KeyUp)
	if len(a.selectedIDs()) != 2 || a.checked.PeekHas(a.ids.Peek().At(2)) {
		t.Fatal("shrink", a.selectedIDs())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	if p := a.batch.Peek(); p == nil || p.targets.n != 2 || p.scope == "" {
		t.Fatal("wrong match selection")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyB)
	if p := a.batch.Peek(); p == nil || p.targets.n != 2 || p.scope != "" {
		t.Fatal("wrong edit selection")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyF6)
	tt.Key(0, ui.KeyDelete)
	eventually(t, tt, func() bool { return a.prompt.Peek() != nil })
	if a.prompt.Peek().title != "从曲库移除 2 首？" {
		t.Fatal(a.prompt.Peek().title)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Key(0, ui.KeyDelete)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyRight)
	if a.prompt.Peek() != nil || len(a.selectedIDs()) != 2 || a.player.ms.Peek() != 0 {
		t.Fatal("editing keys leaked from search")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Key(ui.Cmd, ui.KeyR)
	if a.page.Peek() != settingsPage || a.organizer.Peek() != nil {
		t.Fatal("settings leaked to workspace")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyF1)
	tt.Advance(time.Second)
	if !tt.Focused("搜索快捷键") {
		t.Fatal("help filter not focused")
	}
	tt.Type(ui.ShortcutText(rulesModifiers(), ui.KeyH))
	if !tt.HasExactText("批量规则") || tt.HasExactText(actionsMode) {
		t.Fatal("F1 must show the localized command", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyB))
	tt.Key(ui.Cmd, ui.KeyB)
	if !tt.HasText("批量补全") || tt.HasText("重新读取文件") || a.batch.Peek() != nil {
		t.Fatal("help filter or modal isolation failed", tt.Texts())
	}
}

func TestShortcutTabsAndLyrics(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
	tt.Key(ui.Cmd, ui.Key2)
	if a.tab.Peek() != "lyrics" {
		t.Fatal("simple mode should skip extended fields", a.tab.Peek())
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	if a.tab.Peek() != "tags" {
		t.Fatal("previous tab")
	}
	tt.Key(0, ui.KeyF4)
	tt.Key(ui.Cmd, ui.Key2)
	if a.mode.Peek() != advancedMode || a.tab.Peek() != "extra" {
		t.Fatal("advanced tab order")
	}
	tt.Key(0, ui.KeyF4)
	tt.Key(0, ui.KeyF6)
	tt.Key(ui.Cmd, ui.KeyRight)
	if a.player.ms.Peek() != a.current.Peek().record.Millis {
		t.Fatal("seek should clamp to duration")
	}
	tt.Key(ui.Cmd, ui.KeyLeft)
	if a.player.ms.Peek() != 0 {
		t.Fatal("seek before start")
	}
	a.c.Post(func() { a.set(a.current.Peek(), lyrics.Main, []string{"[00:00.100]风\n[00:00.850]雨"}) })
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyL)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil })
	d := a.studio.Peek()
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.KeyJ)
	tt.Key(ui.Cmd, ui.KeyL)
	if d.mode.Peek() != "word" || !d.loop.Peek() || a.player.ms.Peek() != 100 {
		t.Fatal("lyric shortcuts", d.mode.Peek(), d.loop.Peek(), a.player.ms.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyE)
	if !d.sourceOpen.Peek() || a.organizer.Peek() != nil {
		t.Fatal("Ctrl+E should edit source only")
	}
	if err := tt.Focus("多行歌词源文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("[00:00.300]花")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if d.sourceOpen.Peek() || a.studio.Peek() != d || d.selected().Text != "花" {
		t.Fatal("source shortcut applied to wrong layer")
	}
	tt.Key(0, ui.KeyF6)
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.selected().Text != "风" {
		t.Fatal("undo")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if d.selected().Text != "花" {
		t.Fatal("redo")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.420s", issues)
	}
}
