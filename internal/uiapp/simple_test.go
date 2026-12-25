package uiapp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func TestSimpleFilenameAndModes(t *testing.T) {
	original, err := os.ReadFile(tempWave(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "01 - 青空 - 潮汐.wav")
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Advance(time.Second)
	if tt.HasExactText("简单") || tt.HasExactText("进阶") || tt.HasText("扩展") || tt.HasExactText("编辑音轨号") || tt.HasText("整理与导出") ||
		!tt.HasExactText("潮汐") || !tt.HasExactText("青空") || a.dirty.PeekLen() != 0 {
		t.Fatal("unexpected first edit", tt.Texts())
	}
	clickControl(t, tt, "互换")
	if a.dirty.PeekLen() != 0 {
		t.Fatal("swapping the preview should not edit the song")
	}
	clickControl(t, tt, "一键填入")
	e := a.current.Peek()
	if e.track().Title != "青空" || e.track().Artist != "潮汐" || len(a.past) != 1 || tt.HasText("一键填入") {
		t.Fatal("suggestion should be one draft step", e.patch)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.dirty.PeekLen() == 0 && tt.HasText("一键填入") })
	if err := tt.Focus("编辑曲名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("手填曲名")
	if !tt.Focused("编辑曲名") || tt.HasExactText("潮汐") || !tt.HasExactText("青空") || tt.HasExactText("互换") {
		t.Fatal("typing should update the suggestion without replacing the field", tt.Texts())
	}
	clickControl(t, tt, "一键填入")
	e, list := a.current.Peek(), a.list
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "切换到进阶")
	if !tt.HasText("扩展") || !tt.HasText("整理与导出") || !tt.HasExactText("编辑音轨号") {
		t.Fatal("advanced tools not visible", tt.Texts())
	}
	if err := tt.Focus("编辑发行日期"); err != nil {
		t.Fatal(err)
	}
	tt.Type("2026")
	clickControl(t, tt, "扩展")
	clickControl(t, tt, "偏好设置")
	if !tt.Checked("进阶") {
		t.Fatal("settings should reflect the active editing mode")
	}
	clickControl(t, tt, "简单")
	clickControl(t, tt, "完成")
	if a.tab.Peek() != "tags" || !tt.HasText("还有 1 项修改") || a.current.Peek() != e || a.list != list || !a.selectAll.Peek() {
		t.Fatal("mode switch lost context", tt.Texts())
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, original) {
		t.Fatal("file modified before saving", err)
	}
	tt.Key(0, ui.KeyEscape)
	clickControl(t, tt, "保存当前歌曲")
	eventually(t, tt, func() bool {
		return !a.writing.Peek() && a.current.Peek() != nil && a.current.Peek() != e && a.dirty.PeekLen() == 0
	})
	r, err := media.Read(file)
	if err != nil || r.Title != "手填曲名" || r.Artist != "青空" || r.Tags.First("DATE") != "2026" || a.current.Peek().receipt.Backup == "" {
		t.Fatal("saved song or backup", r.Tags, err)
	}
	if issues := tt.Untracked(); len(issues) != 0 {
		t.Fatalf("untracked: %.420s", issues)
	}
}

func TestSimpleFolderCover(t *testing.T) {
	file := tempWave(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "cover.png"), Logo(), 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return tt.HasExactText("用这张封面") })
	e := a.current.Peek()
	if e.track().HasCover || a.dirty.PeekLen() != 0 {
		t.Fatal("folder preview created a draft")
	}
	clickControl(t, tt, "用这张封面")
	if !e.patch.ChangeCover || !bytes.Equal(e.art(), Logo()) || !tt.HasText("1 项未保存") || tt.HasText("尚未写入文件") {
		t.Fatal("folder cover not staged")
	}
	if got, err := media.Read(file); err != nil || got.HasCover {
		t.Fatal("folder cover written before save", err)
	}
}

func TestSimpleAddLyrics(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	e := a.current.Peek()
	a.c.Post(func() {
		a.apply(e, media.Patch{Tags: media.Tags{"LYRICS:TRANSLATION": {"保留译文"}}})
		e.lyricKey.Set("LYRICS:TRANSLATION")
	})
	eventually(t, tt, func() bool { return tt.HasText("缺少歌词原文") })
	clickControl(t, tt, "添加歌词")
	if !tt.Focused("歌词文本") {
		t.Fatal("添加歌词应直接进入原文输入框")
	}
	tt.Type("原文")
	if e.track().Tags.First("LYRICS") != "原文" || e.track().Tags.First("LYRICS:TRANSLATION") != "保留译文" {
		t.Fatal("adding lyrics overwrote a companion lane", e.patch)
	}
}

func TestSimpleBatchOptions(t *testing.T) {
	a, tt := newTestView(t, tempWave(t), tempWave(t))
	tt.Resize(940, 580)
	eventually(t, tt, func() bool { return a.ids.Peek().Len() == 2 && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "批量编辑")
	if !tt.Focused("批量艺术家") {
		t.Fatal("first batch input should be ready for typing")
	}
	tt.Type("  ")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.batch.Peek() == nil || tt.HasText("请填写需要修改的字段") || a.writing.Peek() {
		t.Fatal("empty batch should not submit")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if !tt.HasExactText("批量艺术家") || tt.HasExactText("批量发行日期") {
		t.Fatal("unexpected simple batch fields", tt.Texts())
	}
	if !tt.HasExactText("保存时备份上一版") || tt.HasText("允许覆盖已有内容") || tt.HasText("已有草稿") {
		t.Fatal("unexpected routine warning", tt.Texts())
	}
	clickControl(t, tt, "只填入空字段")
	if !tt.HasText("允许覆盖已有内容") {
		t.Fatal("missing overwrite warning")
	}
	clickControl(t, tt, "只填入空字段")
	clickControl(t, tt, "更多字段")
	if err := tt.Focus("批量发行日期"); err != nil {
		t.Fatal(err)
	}
	tt.Type("2026")
	clickControl(t, tt, "批量补全…")
	if tt.HasExactText("并发补全数量") || !tt.Checked("跳过已补全") {
		t.Fatal("unexpected default match options", tt.Texts())
	}
	clickControl(t, tt, "更多匹配选项")
	if _, ok := tt.Find("选择最低匹配度"); !ok {
		t.Fatal("missing match options", tt.Texts())
	}
	if box, ok := tt.Find("预览差异"); !ok || box.Y+box.H > 580 {
		t.Fatal("preview outside compact window", box)
	}
	clickControl(t, tt, "返回批量编辑")
	if !tt.HasExactText("批量发行日期") || a.batch.Peek().form.text["DATE"] != "2026" {
		t.Fatal("returned form hid an edit", tt.Texts())
	}
	clickControl(t, tt, "取消")
	a.c.Post(func() { a.threshold.Set(90); a.batchMatch(match.All) })
	tt.Frame()
	if !tt.HasExactText("选择最低匹配度") || tt.HasExactText("更多匹配选项") || a.dirty.PeekLen() != 0 {
		t.Fatal("a non-default threshold should be visible", tt.Texts())
	}
}

func TestEditingModeRestored(t *testing.T) {
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return !a.loading.Peek() && tt.HasText("选择音乐文件") })
	if tt.HasExactText("编辑模式") || !tt.HasExactText("可一次选择多首") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "偏好设置")
	if !tt.Checked("简单") || !tt.HasText("音轨号") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "进阶")
	clickControl(t, tt, "完成")
	if !tt.HasExactText(keyText("Ctrl + O")) {
		t.Fatal(tt.Texts())
	}
	a.shutdown()
	next := New(a.db, nil)
	defer next.shutdown()
	if next.mode.Peek() != advancedMode || next.tab.Peek() != "tags" {
		t.Fatal("mode not restored on immediate exit")
	}
	if loadChoices(`{"Mode":34}`, nil).Mode != simpleMode || loadChoices(`{"Tab":"extra"}`, nil).Mode != advancedMode {
		t.Fatal("invalid mode or legacy extended tab not handled")
	}
}

func TestFilenameHintRespectsExistingTags(t *testing.T) {
	hint := suggestFilename("01 - 潮汐 - 青空.flac")
	e := &editor{record: media.Record{Tags: media.Tags{"ARTIST": {"青空"}}}}
	if got := hint.blanks(e); got != (filenameHint{title: "潮汐"}) {
		t.Fatal("existing artist should disambiguate reversed names", got)
	}
	e.record.Tags = media.Tags{"TITLE": {"潮汐"}}
	if got := hint.blanks(e); got != (filenameHint{artist: "青空"}) {
		t.Fatal("existing title should disambiguate reversed names", got)
	}
	e.patch.Tags = media.Tags{"TITLE": nil, "ARTIST": {"新名字"}}
	if got := hint.blanks(e); got != (filenameHint{}) {
		t.Fatal("intentional removal or edit was overwritten", got)
	}
}

type titleOnlyClient struct{ onlineClient }

func (titleOnlyClient) ResolveWith(_ context.Context, c match.Candidate, _ string, _ match.Options) match.Resolved {
	c.Tags = media.Tags{"TITLE": {c.Title}}
	c.Lyrics, c.Translation = "", ""
	return match.Resolved{Candidate: c}
}

func TestMatchSwitchByMode(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.online = titleOnlyClient{}
	for _, mode := range []int{simpleMode, advancedMode} {
		var p *matchPanel
		a.c.Post(func() {
			a.mode.Set(mode)
			p = previewMatch(a, match.All)
		})
		tt.Frame()
		tt.Advance(time.Second)
		if tt.HasExactText("已选来源") != (mode == advancedMode) {
			t.Fatal("source controls don't match the mode", tt.Texts())
		}
		if mode == simpleMode {
			original := p.detail.Peek()
			a.c.Post(func() { p.manual = true; a.selectResult(p, original.Candidate) })
			eventually(t, tt, func() bool { return p.detail.Peek() != nil && p.detail.Peek() != original })
			if got := p.combined(); len(got.Tags) != 1 || got.Tags.First("TITLE") != "海岸線" {
				t.Fatal("retry kept fields that no longer appear", got)
			}
		}
		clickControl(t, tt, "海岸線 (Live)")
		eventually(t, tt, func() bool { return p.detail.Peek() != nil && p.detail.Peek().Candidate.ID == "d" })
		got := p.combined()
		if mode == simpleMode {
			if !got.Empty() {
				t.Fatal("conflicting live version was preselected", got)
			}
			clickControl(t, tt, "应用 曲名")
			if p.combined().Tags.First("TITLE") != "海岸線 (Live)" {
				t.Fatal("manual selection should still be available")
			}
		} else if got.Tags.First("TITLE") != "海岸線" || got.Tags.First("LYRICS") == "" {
			t.Fatal("advanced selection lost earlier sources", got)
		}
		clickControl(t, tt, "取消")
		tt.Advance(time.Second)
	}
	if a.dirty.PeekLen() != 0 {
		t.Fatal("looking at candidates should not edit the song")
	}
}
