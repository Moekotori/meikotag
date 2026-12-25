package uiapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestDeskSidecarGroup(t *testing.T) {
	path := tempWave(t)
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	for ext, body := range map[string]string{".lrc": "[ti:归途]\n[00:00.10]山风\n[00:00.50]月色", ".en.lrc": "[00:00.10]Wind\n[00:00.50]Moonlight"} {
		if err := os.WriteFile(stem+ext, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyL)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("发现 2 份同名歌词") })
	d := a.studio.Peek()
	tt.Advance(time.Second)
	clickControl(t, tt, "全部载入")
	eventually(t, tt, func() bool { return d.importing.Peek() != nil })
	if d.changed() || len(d.importing.Peek().lanes) != 2 {
		t.Fatal("group should await confirmation")
	}
	clickControl(t, tt, "载入编辑器")
	if got := d.book.Cues; len(got) != 2 || got[0].Text != "山风" || got[1].Translation != "Moonlight" || a.dirty.PeekLen() != 0 {
		t.Fatalf("unexpected lyrics %+v", got)
	}
	clickControl(t, tt, "撤销上一步  ·  Ctrl+Z")
	if d.changed() || d.selected().Text != "" {
		t.Fatal("group not undone")
	}
}

func TestQuickSidecarUsesOriginal(t *testing.T) {
	path := tempWave(t)
	file := strings.TrimSuffix(path, filepath.Ext(path)) + ".lrc"
	text := "[00:00.100]夏天"
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	e := a.current.Peek()
	a.c.Post(func() {
		a.apply(e, media.Patch{Tags: media.Tags{lyrics.Trans: {"Summer"}}})
		e.lyricKey.Set(lyrics.Trans)
		a.tab.Set("lyrics")
	})
	eventually(t, tt, func() bool { return tt.HasText(filepath.Base(file)) })
	clickControl(t, tt, "载入")
	eventually(t, tt, func() bool { return a.prompt.Peek() != nil || len(e.values(lyrics.Main)) > 0 })
	if a.prompt.Peek() != nil || e.lyricKey.Peek() != lyrics.Main || firstValue(e.values(lyrics.Main)) != text ||
		firstValue(e.values(lyrics.Trans)) != "Summer" || tt.HasText(filepath.Base(file)) {
		t.Fatal("single import used the wrong lane or left its banner visible", e.patch.Tags)
	}
	clickControl(t, tt, "歌词选项")
	if err := tt.Hover("同名歌词"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText(filepath.Base(file)) {
		t.Fatal("reimport should remain available from the menu")
	}
}

func TestDeskLoadUndoAndSave(t *testing.T) {
	path := tempWave(t)
	sidecar := strings.TrimSuffix(path, filepath.Ext(path)) + ".lrc"
	if err := os.WriteFile(sidecar, []byte("[00:00.100]山风\n[00:00.500]月色"), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	defer a.shutdown()
	tt.Resize(940, 580)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyL)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText(filepath.Base(sidecar)) })
	d := a.studio.Peek()
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyS)
	if a.studio.Peek() != d || a.writing.Peek() {
		t.Fatal("saving an unchanged song closed the editor")
	}
	for _, name := range []string{"导入", "导出", "歌词保存格式", "应用到草稿", "保存当前歌曲"} {
		if box, ok := tt.Find(name); !ok || box.W <= 0 || box.X < 0 || box.X+box.W > 940 {
			t.Fatal(name, box)
		}
	}
	load := func() {
		t.Helper()
		clickControl(t, tt, "载入")
		eventually(t, tt, func() bool { return d.changed() || d.importing.Peek() != nil })
		if d.importing.Peek() != nil || d.selected().Text != "山风" || a.dirty.PeekLen() != 0 {
			t.Fatal("single original should load only into the empty editor")
		}
	}
	load()
	tt.Key(ui.Cmd, ui.KeyZ)
	if d.changed() || d.selected().Text != "" {
		t.Fatal("single import could not be undone")
	}
	load()
	if tt.HasText(filepath.Base(sidecar)) {
		t.Fatal("the loaded sidecar is still advertised")
	}
	clickControl(t, tt, "导入")
	if err := tt.Hover("同名歌词"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	clickControl(t, tt, filepath.Base(sidecar))
	eventually(t, tt, func() bool { return d.importing.Peek() != nil })
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	clickControl(t, tt, "保存当前歌曲")
	eventually(t, tt, func() bool { return a.studio.Peek() == nil && !a.writing.Peek() && a.current.Peek() != nil })
	r, err := media.Read(path)
	_, backup := a.db.Receipt(path)
	if err != nil || !strings.Contains(r.Tags.First(lyrics.Main), "山风") || !backup || a.dirty.PeekLen() != 0 {
		t.Fatal(r.Tags, err, backup)
	}
}

func TestDeskBackKeepsDraft(t *testing.T) {
	path := tempWave(t)
	a, tt := newTestView(t, path)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyL)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil })
	tt.Key(ui.Cmd, ui.KeyE)
	tt.Advance(time.Second)
	if !tt.Focused("多行歌词源文") {
		t.Fatal("source should accept typing immediately")
	}
	tt.Type("[00:00.100]夏日")
	tt.Key(ui.Cmd, ui.KeyEnter)
	clickControl(t, tt, "返回曲库")
	tt.Advance(time.Second)
	clickControl(t, tt, "取消")
	if a.studio.Peek() == nil || a.studio.Peek().selected().Text != "夏日" {
		t.Fatal("cancel lost the edit")
	}
	clickControl(t, tt, "返回曲库")
	tt.Advance(time.Second)
	clickControl(t, tt, "应用到草稿")
	r, err := media.Read(path)
	if err != nil || a.studio.Peek() != nil || a.dirty.PeekLen() != 1 || !strings.Contains(a.current.Peek().track().Tags.First(lyrics.Main), "夏日") || r.Tags.First(lyrics.Main) != "" {
		t.Fatal("back should stage the changes and leave the file untouched", err)
	}
}

func TestDeskOnlineLyrics(t *testing.T) {
	file := tempWave(t)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.c.Post(func() { a.openDesk(a.current.Peek()) })
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("补全歌词") })
	d := a.studio.Peek()
	a.c.Post(func() {
		p := previewMatch(a, match.OnlyLyrics)
		p.desk = d
	})
	tt.Advance(time.Second)
	if tt.HasText("仅封面") || !tt.HasText("仅歌词") {
		t.Fatal("lookup expanded beyond lyrics")
	}
	if err := tt.Click("应用所选  ·  2 项"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(d.book.Cues) != 2 || d.selected().Start != 1100 || d.selected().Translation == "" || a.studio.Peek() != d || a.dirty.PeekLen() != 0 || a.current.Peek().track().HasLyrics {
		t.Fatalf("lookup leaked into song: %+v", d.selected())
	}
	if err := tt.Click("撤销上一步  ·  Ctrl+Z"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.changed() || d.selected().Text != "" || d.selected().Translation != "" {
		t.Fatal("lookup not undone as a group")
	}
	if err := d.loadLanes(map[string]string{lyrics.Main: "[00:00.100]A", lyrics.Trans: "[00:00.110]B"}, false); err == nil || d.changed() || d.selected().Text != "" {
		t.Fatal("mismatched lyrics replaced current text")
	}
}

func TestSynchronizedWordEvents(t *testing.T) {
	file := tempWave(t)
	src, err := media.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	const key = "SYLT:zho:同步"
	book, err := lyrics.OpenSheet(media.Tags{key: {"[00:00.100]蓝天"}}, 1000, key)
	if err != nil {
		t.Fatal(err)
	}
	book.Cues = append(book.Cues, lyrics.Cue{Start: 700, Text: "海"})
	if _, err = book.Patch(); err != nil {
		t.Fatal(err)
	}
	if err = book.Segment(0, true, 0); err != nil {
		t.Fatal(err)
	}
	tags, err := book.Patch()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = media.Save(t.Context(), src, media.Patch{Tags: tags}, false); err != nil {
		t.Fatal(err)
	}
	got, err := media.Read(file)
	if err != nil || got.Tags.First(key) != "[00:00.100]蓝\n[00:00.400]天\n[00:00.700]海" {
		t.Fatal(got.Tags, err)
	}
}

func TestIndependentLyrics(t *testing.T) {
	name := filepath.Join(t.TempDir(), "standalone.lrc")
	const original = "[00:01.500]Rain\n[00:04.000]Sea"
	if err := os.WriteFile(name, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, name)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && !a.querying.Peek() && tt.HasText("standalone.lrc") })
	d := a.studio.Peek()
	if d.file == nil || a.current.Peek() != nil || a.ids.Peek().Len() > 0 {
		t.Fatal("independent lyric file entered music library")
	}
	if e := tt.Click("编辑源文或粘贴多行歌词"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if e := tt.Focus("多行歌词源文"); e != nil {
		t.Fatal(e)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("[00:02.000]春天")
	if e := tt.Click("载入时间轴"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if d.selected().Text != "春天" || d.selected().Start != 2000 {
		t.Fatal(d.selected())
	}
	if e := tt.Click("返回曲库"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if e := tt.Click("放弃更改"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if a.studio.Peek() != nil {
		t.Fatal("could not return to library")
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != original {
		t.Fatal("source modified")
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.480s", issues)
	}
}
func TestDetailedLyrics(t *testing.T) {
	file := tempWave(t)
	original, err := media.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = media.Save(t.Context(), original, media.Patch{Tags: media.Tags{lyrics.Main: {"[00:00.100]光和风\n[00:00.850]夏天"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return !a.querying.Peek() && !a.scanning.Peek() && a.current.Peek() != nil })
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(name, err)
		}
		tt.Frame()
	}
	input := func(name, value string) {
		t.Helper()
		if err := tt.Focus(name); err != nil {
			t.Fatal(name, err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	click("歌词")
	click("详细编辑")
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("逐字") })
	d := a.studio.Peek()
	input("本行翻译", "light and wind")
	input("本行罗马音", "hikari")
	click("逐字")
	click("按字划分")
	if len(d.selected().Words) != 3 {
		t.Fatal(d.selected())
	}
	r, ok := tt.Find("逐字时间轴")
	if !ok {
		t.Fatal("timeline is missing")
	}
	at := func(ms int64) ui.Point { return ui.Point{X: r.X + d.axis(r.W).left(ms), Y: r.Y + r.H - 18} }
	tt.Drag(at(350), at(410))
	tt.Frame()
	gotTime := d.selected().Words[1].Start
	if gotTime < 407 || gotTime > 413 || d.selected().Words[0].End != gotTime {
		t.Fatalf("dragged boundary = %d", gotTime)
	}
	click("撤销上一步  ·  Ctrl+Z")
	if d.selected().Words[1].Start != 350 {
		t.Fatal("drag undo")
	}
	click("合并下一字")
	if len(d.selected().Words) != 2 {
		t.Fatal("merge failed")
	}
	click("撤销上一步  ·  Ctrl+Z")
	if len(d.selected().Words) != 3 {
		t.Fatal("undo failed")
	}
	click("重做  ·  Ctrl+Y")
	if len(d.selected().Words) != 2 {
		t.Fatal("redo failed")
	}
	click("撤销上一步  ·  Ctrl+Z")
	a.c.Post(func() { a.player.seek(125) })
	tt.Frame()
	click("打轴并前进")
	if d.word.Peek() != 1 || d.selected().Words[0].Start != 125 {
		t.Fatal(d.selected())
	}
	click("逐行")
	click("调整多行时间")
	tt.Advance(time.Second)
	input("调整毫秒数", "10")
	click("应用偏移")
	tt.Advance(time.Second)
	if d.selected().Start != 135 || d.selected().Words[0].Start != 135 {
		t.Fatalf("shift %+v", d.selected())
	}
	click("应用到草稿")
	if a.studio.Peek() != nil || a.dirty.PeekLen() != 1 {
		t.Fatal("missing draft")
	}
	if src, _ := media.Read(file); src.Tags.First(lyrics.Trans) != "" {
		t.Fatal("premature disk write")
	}
	click("保存当前歌曲")
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.current.Peek() != nil && a.dirty.PeekLen() == 0 })
	got, e := media.Read(file)
	if e != nil || !strings.Contains(got.Tags.First(lyrics.Trans), "light and wind") || !strings.Contains(got.Tags.First(lyrics.Word), "<00:00.135>光") {
		t.Fatal(got.Tags, e)
	}
	book, e := lyrics.OpenSheet(got.Tags, 1000, lyrics.Main)
	if e != nil || len(book.Cues) != 2 || len(book.Cues[0].Words) != 3 || book.Cues[0].Roman != "hikari" {
		t.Fatal(book, e)
	}
	if issues := tt.Untracked(); len(issues) > 0 {
		t.Fatalf("untracked: %.550s", issues)
	}
}

func TestMixedHistoryRestoresEditedRow(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	book := &lyrics.Sheet{Cues: make([]lyrics.Cue, 10000)}
	book.Cues[1].Text = "b"
	book.Cues[0].Text = "a"
	d := newDesk(a, nil, book)
	d.setText(0, lyrics.Main, "aa")
	d.setText(0, lyrics.Main, "aaa")
	if len(d.before) != 1 || d.before[0].book != nil || d.before[0].change == nil || d.book != book {
		t.Fatal("single-row edits must share the sheet")
	}
	d.current.Set(1)
	d.setText(1, lyrics.Main, "bb")
	if len(d.before) != 2 {
		t.Fatal("coalesced changes to different rows")
	}
	if !d.mutate(func(b *lyrics.Sheet) error { b.Cues = b.Cues[1:]; return nil }) {
		t.Fatal("structural change")
	}
	d.selectRow(0, false, false)
	d.setText(0, lyrics.Main, "last")
	d.selectRow(5, false, false)
	d.history(false)
	if d.cue(0).Text != "bb" || len(d.book.Cues) != 9999 {
		t.Fatal("wrong cue restored")
	}
	d.history(false)
	if d.cue(0).Text != "aaa" || d.cue(1).Text != "bb" || len(d.book.Cues) != 10000 {
		t.Fatal("wrong sheet restored")
	}
	d.history(false)
	d.history(false)
	if d.changed() || d.cue(0).Text != "a" || d.cue(1).Text != "b" {
		t.Fatal("undo did not restore original")
	}
	for range 4 {
		d.history(true)
	}
	if d.cue(0).Text != "last" || d.current.Peek() != 5 {
		t.Fatal("redo after cursor move")
	}
	d.history(false)
	d.setText(0, lyrics.Main, "branch")
	if len(d.after) != 0 || d.cue(0).Text != "branch" {
		t.Fatal("redo was not cleared")
	}
}
