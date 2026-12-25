package uiapp

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPracticeOnEmptyLibrary(t *testing.T) {
	a, tt := newTestView(t)
	tt.Resize(940, 580)
	eventually(t, tt, func() bool { return !a.loading.Peek() && tt.HasText("用示例练习") })
	if a.practice.Peek() {
		t.Fatal("a guide should never block the file picker")
	}
	clickControl(t, tt, "用示例练习")
	tt.Advance(time.Second)
	if tt.DropFiles(ui.Point{X: 470, Y: 250}, tempWave(t)) || a.scanning.Peek() {
		t.Fatal("practice passed a file drop through to the library")
	}
	clickControl(t, tt, "互换")
	if !tt.HasText("现在歌名和歌手反了") {
		t.Fatal("missing correction", tt.Texts())
	}
	clickControl(t, tt, "互换")
	clickControl(t, tt, "一键填入")
	clickControl(t, tt, "上一步")
	clickControl(t, tt, "一键填入")
	if err := tt.Focus("练习曲名"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新的歌名")
	clickControl(t, tt, "模拟保存")
	if !tt.HasExactText("新的歌名") || !tt.HasExactText("夏野") || !tt.HasText("练习完成") {
		t.Fatal("result did not reflect the exercise", tt.Texts())
	}
	if b, ok := tt.Find("选择自己的歌曲"); !ok || b.Y+b.H > 580 {
		t.Fatal("file picker out of reach", b)
	}
	clickControl(t, tt, "再练一次")
	clickControl(t, tt, "一键填入")
	tt.Key(ui.Cmd, ui.KeyS)
	if !tt.HasExactText("归途") || !tt.HasText("练习完成") {
		t.Fatal("restart should use the original song", tt.Texts())
	}
	clickControl(t, tt, "回到首页")
	tt.Advance(time.Second)
	if a.practice.Peek() || a.current.Peek() != nil || a.ids.Peek().Len() != 0 || a.counts.Peek().All != 0 ||
		len(a.drafts) != 0 || a.dirty.PeekLen() != 0 || len(a.past) != 0 || a.writing.Peek() {
		t.Fatal("practice leaked into the empty library")
	}
	if ids, err := a.db.DraftIDs(); err != nil || len(ids) != 0 {
		t.Fatal("practice persisted a draft", ids, err)
	}
	if issues := tt.Untracked(); len(issues) != 0 {
		t.Fatalf("untracked: %.320s", issues)
	}
}

func TestPracticeProtectsRealDraft(t *testing.T) {
	path := tempWave(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	e := a.current.Peek()
	clickControl(t, tt, "看示例")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if err := tt.Focus("编辑曲名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("真实草稿")
	past := len(a.past)
	if !tt.Focused("编辑曲名") || !tt.HasExactText("1 项未保存") || tt.HasExactText("核对修改") {
		t.Fatal("draft hint stole input focus", tt.Texts())
	}
	tt.SetSystemMenus(false)
	clickControl(t, tt, "使用指南")
	tt.Advance(time.Second)
	clickControl(t, tt, "新手练习…")
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyS)
	if a.writing.Peek() || a.batch.Peek() != nil || !a.practice.Peek() {
		t.Fatal("save shortcut reached the workspace")
	}
	clickControl(t, tt, "一键填入")
	if err := tt.Focus("练习艺术家"); err != nil {
		t.Fatal(err)
	}
	tt.Type("乐队")
	tt.Key(ui.Cmd, ui.KeyS)
	if !tt.HasText("练习完成") || !tt.HasText("乐队") {
		t.Fatal("save shortcut should finish only the exercise", tt.Texts())
	}
	clickControl(t, tt, "返回曲库")
	tt.Advance(time.Second)
	if e != a.current.Peek() || e.track().Title != "真实草稿" || e.track().Artist != "" ||
		a.dirty.PeekLen() != 1 || len(a.past) != past || a.writing.Peek() || a.hideTips.Peek() {
		t.Fatal("practice affected the real song")
	}
	clickControl(t, tt, "查看更改")
	tt.Advance(time.Second)
	if !tt.HasExactText("查看更改") || !tt.HasExactText("还原 曲名") || tt.HasText("只勾选要还原的项") {
		t.Fatal("missing review guidance", tt.Texts())
	}
	clickControl(t, tt, "继续编辑")
	tt.Advance(time.Second)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(before, got) {
		t.Fatal("real file changed in practice", err)
	}
	clickControl(t, tt, "保存当前歌曲")
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.current.Peek() != nil && a.current.Peek() != e })
	if !a.hideTips.Peek() || tt.HasText("看示例") || a.current.Peek().record.Title != "真实草稿" || a.current.Peek().receipt.Backup == "" {
		t.Fatal("tips should retire on successful save", tt.Texts())
	}
}

func TestGuideDismissAndReopen(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() && tt.HasExactText("跳过引导") })
	clickControl(t, tt, "跳过引导")
	if tt.HasText("用示例练习") || !tt.HasText("选择音乐文件") {
		t.Fatal("skipping the guide should leave the real commands", tt.Texts())
	}
	a.shutdown()
	b := New(a.db, nil)
	view := ui.NewTester(b.View, 940, 580)
	defer view.Close()
	view.SetSystemMenus(false)
	eventually(t, view, func() bool { return !b.loading.Peek() && view.HasText("选择音乐文件") })
	if view.HasText("用示例练习") || !b.hideTips.Peek() {
		t.Fatal("skip was forgotten")
	}
	clickControl(t, view, "使用指南")
	view.Advance(time.Second)
	clickControl(t, view, "显示新手提示")
	view.Advance(time.Second)
	if !view.HasText("用示例练习") {
		t.Fatal("cannot reopen tips")
	}
	clickControl(t, view, "进阶")
	if view.HasText("跳过引导") || !view.HasText("Ctrl + O") {
		t.Fatal("advanced workspace should remain uncluttered")
	}
	clickControl(t, view, "使用指南")
	view.Advance(time.Second)
	clickControl(t, view, "新手练习…")
	view.Advance(time.Second)
	view.Key(0, ui.KeyEscape)
	view.Advance(time.Second)
	if b.practice.Peek() || b.mode.Peek() != advancedMode || b.hideTips.Peek() {
		t.Fatal("practice changed the active mode or tip preference")
	}
}

func TestGuideByTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "guide.lrc")
	if err := os.WriteFile(path, []byte("[00:00.00]夏天"), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	tt.SetTitleBar(ui.TitleBar{Height: 43, Right: 138})
	tt.Resize(940, 580)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText(keyText("Ctrl+S 另存为新文件")) })
	clickControl(t, tt, "返回曲库")
	eventually(t, tt, func() bool { return a.studio.Peek() == nil && !a.loading.Peek() })
	if !tt.DropFiles(ui.Point{X: 150, Y: 200}, tempWave(t)) {
		t.Fatal("the normal workspace should accept music")
	}
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	clickControl(t, tt, "选择歌曲")
	if !tt.HasText("Ctrl+A 全选") || tt.HasExactText("看示例") {
		t.Fatal("selection instructions", tt.Texts())
	}
	clickControl(t, tt, "全选")
	if !tt.HasText("当前歌曲，多首请用「批量编辑」") {
		t.Fatal("missing editor scope guidance after selecting a song", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	clickControl(t, tt, "封面")
	if !tt.HasText("拖入图片或选择本地封面") {
		t.Fatal("no cover guidance")
	}
	clickControl(t, tt, "歌词")
	if tt.HasText("直接粘贴歌词") || !tt.HasText("歌词文本") || !tt.HasText("导入") {
		t.Fatal("missing lyric editor or duplicate guidance")
	}
	clickControl(t, tt, "详细编辑")
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText(keyText("Ctrl+Enter 应用到草稿")) })
	clickControl(t, tt, "隐藏新手提示")
	if tt.HasText(keyText("Ctrl+Enter 应用到草稿")) || !tt.HasExactText("应用到草稿") || !tt.HasExactText("保存当前歌曲") {
		t.Fatal("dismissing the hint hid real controls", tt.Texts())
	}
}
