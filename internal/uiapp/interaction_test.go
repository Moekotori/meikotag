package uiapp

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

func clickControl(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(name, err)
	}
	tt.Frame()
}

func TestLibrarySearchSelectionAndStep(t *testing.T) {
	file := tempWave(t)
	dir := filepath.Dir(file)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"潮声.wav", "沙滩.wav", "海港.wav"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, dir)
	eventually(t, tt, func() bool {
		return !a.scanning.Peek() && !a.querying.Peek() && a.current.Peek() != nil && a.ids.Peek().Len() == 4 && tt.HasText("海港")
	})
	ids := a.ids.Peek()
	row := func(i int, mods ui.Modifiers) {
		t.Helper()
		list, ok := tt.Find("曲目列表")
		if !ok {
			t.Fatal("no results list")
		}
		tt.HoldModifiers(mods)
		tt.ClickAt(ui.Point{X: list.X + 147, Y: list.Y + float32(i*trackHeight+trackHeight/2)})
		tt.HoldModifiers(0)
	}
	row(0, 0)
	row(1, ui.Cmd)
	if sel := a.selectedIDs(); len(sel) != 2 || !slices.Contains(sel, ids.At(0)) || !slices.Contains(sel, ids.At(1)) {
		t.Fatalf("Ctrl+click should include prior active row, got %v", sel)
	}
	row(2, ui.Shift)
	if sel := a.selectedIDs(); len(sel) != 3 || !slices.Contains(sel, ids.At(2)) {
		t.Fatalf("Shift click did not extend the selection: %v", sel)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if len(a.selectedIDs()) != 4 {
		t.Fatal("select all")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if !a.multi.Peek() || len(a.selectedIDs()) != 0 {
		t.Fatal("empty selection must not target the active row")
	}
	clickControl(t, tt, "勾选 海港")
	if len(a.selectedIDs()) != 1 || !tt.Checked("勾选 海港") {
		t.Fatal("checkbox must toggle once")
	}
	tt.Key(0, ui.KeyEscape)
	if a.multi.Peek() {
		t.Fatal("escape did not end selection")
	}
	row(0, 0)
	awaitRow := func(i int) {
		t.Helper()
		eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().record.ID == ids.At(i) })
		if a.player.auditionID != 0 || a.player.busy.Peek() || a.player.playing.Peek() {
			t.Fatal("paused step started playback")
		}
	}
	awaitRow(0)
	// Stall the decoder without sleeping. A slow selection keeps the
	// form's geometry briefly but cannot edit or save the previous song.
	for range cap(a.loader.slots) {
		a.loader.slots <- struct{}{}
	}
	old := a.current.Peek()
	box, ok := tt.Find("编辑曲名")
	if !ok {
		t.Fatal("missing title field")
	}
	clickControl(t, tt, "下一首")
	if a.current.Peek() != nil || tt.HasText("正在读取歌曲…") {
		t.Fatal("brief read should not flash a loading screen")
	}
	tt.ClickAt(box.Center())
	tt.Type("不可写")
	if tt.Focused("编辑曲名") || !old.patch.Empty() {
		t.Fatal("previous track accepted input while loading")
	}
	tt.Advance(120 * time.Millisecond)
	if !tt.HasText("正在读取歌曲…") {
		t.Fatal("slow read should show loading feedback")
	}
	for range cap(a.loader.slots) {
		<-a.loader.slots
	}
	awaitRow(1)
	tt.Key(ui.Alt, ui.KeyUp)
	awaitRow(0)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("潮声")
	tt.Key(0, ui.KeyEnter)
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 1 && tt.Focused("曲目列表") })
	tt.Key(ui.Cmd, ui.KeySpace)
	if !a.multi.Peek() || len(a.selectedIDs()) != 1 {
		t.Fatal("Ctrl+space did not select current result")
	}
	clickControl(t, tt, "缺少歌词")
	eventually(t, tt, func() bool { return !a.querying.Peek() })
	if a.multi.Peek() || a.search.Peek() != "潮声" || a.ids.Peek().Len() != 1 || a.filter.Peek() != "lyrics" {
		t.Fatal("filtering lost the keyword or retained a batch selection")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("找不到的歌")
	eventually(t, tt, func() bool { return !a.querying.Peek() })
	if a.search.Peek() != "找不到的歌" || a.ids.Peek().Len() != 0 {
		t.Fatal("Ctrl+F did not replace the selection")
	}
	clickControl(t, tt, "清除关键词")
	eventually(t, tt, func() bool { return !a.querying.Peek() })
	if a.ids.Peek().Len() != 4 || a.filter.Peek() != "lyrics" || !tt.Focused("搜索曲库") {
		t.Fatal("clear should preserve filter and focus")
	}
	clickControl(t, tt, "未保存")
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 0 })
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("海港")
	eventually(t, tt, func() bool { return !a.querying.Peek() && tt.HasText("在全部曲目中搜索") })
	clickControl(t, tt, "在全部曲目中搜索")
	eventually(t, tt, func() bool { return !a.querying.Peek() && a.ids.Peek().Len() == 1 })
	if a.search.Peek() != "海港" || a.filter.Peek() != "all" || tt.HasText("在全部曲目中搜索") {
		t.Fatal("expanded search dropped the keyword or retained the filter")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.420s", issues)
	}
}

func TestReviewShowsFirstDifference(t *testing.T) {
	shared := strings.Repeat("夏日の風", 23)
	for _, pair := range [][2]string{
		{"海", "海\n青"},
		{"海  ", "海 "},
		{shared + "\n" + shared + "早", shared + "\n" + shared + "晚"},
		{"", strings.Repeat("風", 125)},
	} {
		left, right := compareText(pair[0], pair[1])
		if left == right || !utf8.ValidString(left) || !utf8.ValidString(right) {
			t.Fatalf("missing or corrupt difference: %q vs %q", left, right)
		}
	}
}

func TestReviewFullLyrics(t *testing.T) {
	body := "[ti:归途]\r\n[ar:夏野]\n[offset:0]\n[00:01.100]第一行 山风\n[00:02.100]第二行 月色\n" + strings.Repeat("风", 5200) + "最后一句"
	pages := lyricPages(body)
	if strings.Join(pages, "") != body || len(pages) != 2 || !utf8.ValidString(pages[0]) {
		t.Fatal("paging must preserve the exact text")
	}
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	e := a.current.Peek()
	a.c.Post(func() { a.apply(e, media.Patch{Tags: media.Tags{"LYRICS": {body}, "TITLE": {"归途"}}}) })
	tt.Advance(time.Second)
	clickControl(t, tt, "查看更改")
	tt.Advance(time.Second)
	if !tt.HasText("第一行 山风") {
		t.Fatal("missing body excerpt", tt.Texts())
	}
	clickControl(t, tt, "还原 曲名")
	clickControl(t, tt, "查看歌词全文")
	tt.Advance(time.Second)
	clickControl(t, tt, "当前草稿下一页")
	tt.Advance(time.Second)
	if err := tt.Focus("当前草稿全文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != pages[1] {
		t.Fatal("missing final page", len(tt.Clipboard()), tt.Texts())
	}
	clickControl(t, tt, "返回更改列表")
	tt.Advance(time.Second)
	if !tt.HasExactText("撤销还原 曲名") || !tt.HasExactText("还原 歌词") || e.patch.Tags.First("LYRICS") != body {
		t.Fatal("viewing lyrics changed the draft or restore choices")
	}
}

func TestReviewRestoresOnlyChosenFields(t *testing.T) {
	file := tempWave(t)
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Resize(990, 640)
	for _, field := range []struct{ name, text string }{{"编辑曲名", "潮汐"}, {"编辑艺术家", "青空"}} {
		if err := tt.Focus(field.name); err != nil {
			t.Fatal(err)
		}
		tt.Type(field.text)
	}
	e := a.current.Peek()
	a.c.Post(func() { a.apply(e, media.Patch{ChangeCover: true, Cover: Logo()}) })
	eventually(t, tt, func() bool { return e.cover.Peek() != nil })
	for _, cancel := range []bool{true, false} {
		clickControl(t, tt, "查看更改")
		tt.Advance(time.Second)
		clickControl(t, tt, "全部还原")
		if !tt.HasExactText("还原 3 项") || len(e.patch.Tags) != 2 || !e.patch.ChangeCover {
			t.Fatal("marking all must leave the draft intact")
		}
		clickControl(t, tt, "撤销全部还原")
		clickControl(t, tt, "还原 曲名")
		clickControl(t, tt, "还原 封面")
		if !tt.HasExactText("撤销还原 曲名") || !tt.HasExactText("撤销还原 封面") {
			t.Fatal("missing per-field undo")
		}
		if cancel {
			tt.Key(0, ui.KeyEscape)
			tt.Advance(time.Second)
			if e.track().Title != "潮汐" || !e.patch.ChangeCover {
				t.Fatal("cancelled review changed the draft")
			}
			continue
		}
		clickControl(t, tt, "撤销还原 曲名")
		if !tt.HasExactText("还原 1 项") {
			t.Fatal("undo did not update pending changes")
		}
		clickControl(t, tt, "还原 曲名")
		clickControl(t, tt, "还原 2 项")
		tt.Advance(time.Second)
	}
	if e.track().Title != "" || e.track().Artist != "青空" || len(e.patch.Tags) != 1 || e.patch.ChangeCover || e.cover.Peek() != nil {
		t.Fatal(e.patch.Tags)
	}
	clickControl(t, tt, "未保存")
	eventually(t, tt, func() bool { return !a.querying.Peek() })
	clickControl(t, tt, "恢复 艺术家")
	eventually(t, tt, func() bool { return !a.querying.Peek() })
	if a.dirty.PeekLen() != 0 || a.ids.Peek().Len() != 0 {
		t.Fatal("last restored field left a stale draft in the list")
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, original) {
		t.Fatal("review wrote the original file")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.420s", issues)
	}
}

func TestLyricFindNudgeAndCancel(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.c.Post(func() {
		e := a.current.Peek()
		a.set(e, lyrics.Main, []string{"[00:00.100]光和风\n[00:00.850]夏天"})
		a.set(e, lyrics.Trans, []string{"[00:00.100]light\n[00:00.850]wind"})
		a.openDesk(e)
	})
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("逐字") })
	d := a.studio.Peek()
	start := a.player.ms.Peek()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("WINd")
	tt.Key(0, ui.KeyF3)
	if d.current.Peek() != 1 || a.player.ms.Peek() != start {
		t.Fatal("translation match should not seek")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("光")
	tt.Key(ui.Shift, ui.KeyF3)
	if d.current.Peek() != 0 || a.player.ms.Peek() != start {
		t.Fatal("reverse match should not seek")
	}
	tt.Key(0, ui.KeyEscape)
	if a.studio.Peek() != d || d.search.Peek() != "" {
		t.Fatal("escape must first clear the search")
	}
	clickControl(t, tt, "逐字")
	clickControl(t, tt, "按字划分")
	clickControl(t, tt, "第2字")
	tt.Key(ui.Alt, ui.KeyRight)
	if w := d.selected().Words; w[1].Start != 360 || w[0].End != 360 {
		t.Fatalf("word nudge: %+v", w)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.selected().Words[1].Start != 350 {
		t.Fatal("one nudge should undo in one step")
	}
	bar, ok := tt.Find("逐字时间轴")
	if !ok {
		t.Fatal("missing ruler")
	}
	point := func(ms int64) ui.Point { return ui.Point{X: bar.X + d.axis(bar.W).left(ms), Y: bar.Y + bar.H - 18} }
	count := len(d.before)
	tt.PressButton(point(350), 0, 1)
	tt.MoveTo(point(400))
	tt.Key(0, ui.KeyEscape)
	tt.ReleaseButton(point(400), 0)
	if a.prompt.Peek() != nil || a.studio.Peek() != d || d.selected().Words[1].Start != 350 || len(d.before) != count {
		t.Fatal("cancelled boundary drag edited a cue or closed the desk")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.420s", issues)
	}
}
