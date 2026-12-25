package uiapp

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestWorkbenchColumnPaging(t *testing.T) {
	l := &columnLayout{albumColumns()}
	for _, space := range []int{0, 180, 250, 316, 442, 740, 1300} {
		p := l.page(space, 0)
		for p.end < len(l.keys) {
			next := l.page(space, p.end)
			if next.start != p.end || next.end <= next.start || l.page(space, next.prev) != p || l.page(1500, next.start).start != 0 {
				t.Fatalf("width %d: %v -> %v", space, p, next)
			}
			p = next
		}
	}
	if validColumns([]string{"TITLE"}) || validColumns([]string{"ARTIST"}) {
		t.Fatal("duplicated pinned column")
	}
}

func TestWorkbenchGuide(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	tt.Advance(time.Second)
	clickControl(t, tt, "使用指南")
	if err := tt.Hover("筛选与批量整理"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "组合筛选…")
	eventually(t, tt, func() bool { return a.work.dialog.Peek() != nil && a.work.dialog.Peek().initial.Mode == filtersMode })
	tt.Key(0, ui.KeyEscape)
	eventually(t, tt, func() bool { return a.work.dialog.Peek() == nil })
}

func TestWorkbenchColumnEdit(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	a.c.Post(func() { a.setColumns([]string{"LABEL", "@FORMAT"}) })
	eventually(t, tt, func() bool { return tt.HasText("晴空唱片") })
	tt.Advance(time.Second)
	row, _ := tt.Find("曲目列表")
	col, ok := tt.Find("按发行厂牌排序")
	if !ok {
		t.Fatal("no column header")
	}
	tt.ClickCount(ui.Point{X: col.X + 16, Y: row.Y + 30}, 2)
	eventually(t, tt, func() bool { _, ok := tt.Find("列表编辑发行厂牌"); return ok })
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("潮声")
	tt.Key(0, ui.KeyEnter)
	eventually(t, tt, func() bool { return tt.HasText("潮声") && len(a.drafts) == 1 })
	readonly, _ := tt.Find("按格式排序")
	tt.ClickCount(ui.Point{X: readonly.X + 12, Y: row.Y + 30}, 2)
	tt.Frame()
	if a.cell.Peek().key != "" {
		t.Fatal("opened read-only column")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return len(a.drafts) == 0 })
}

func TestWorkbenchCompactMenu(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	tt.Resize(940, 580)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyH)
	tt.Advance(time.Second)
	clickControl(t, tt, "操作 1类型")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	eventually(t, tt, func() bool { return textSeen(tt, "预览中确认清除") })
	clickControl(t, tt, "操作 1类型")
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	eventually(t, tt, func() bool { return textSeen(tt, "首有变化") })
	tt.Key(0, ui.KeyEscape)
	eventually(t, tt, func() bool { return a.work.dialog.Peek() == nil })
	if len(a.drafts) != 0 || a.plan.Peek() != nil {
		t.Fatal("exiting the form should leave tracks unchanged")
	}
}

func TestWorkbenchKeepBatchInput(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	tt.Key(ui.Cmd, ui.KeyA)
	a.c.Post(func() { a.choices.ReviewTab = 2; a.batchEdit() })
	eventually(t, tt, func() bool { return textSeen(tt, "2 同值 · 1 空") })
	tt.Advance(time.Second)
	clickControl(t, tt, "2 同值 · 1 空")
	clickControl(t, tt, "批量规则")
	eventually(t, tt, func() bool { return a.work.dialog.Peek() != nil && textSeen(tt, "仅填空") })
	req := a.work.dialog.Peek()
	if len(req.initial.Rules.Steps) != 1 || req.initial.Rules.Steps[0].From != "晴空唱片" {
		t.Fatal(req.initial)
	}
	tt.Advance(time.Second)
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	tt.Advance(time.Second)
	if ui.Untrack(a.plan.Peek().selectedCount) != 1 || a.plan.Peek().focus.Peek() < 0 {
		t.Fatal("wrong initial tab or selection")
	}
	clickControl(t, tt, "返回调整")
	tt.Advance(time.Second)
	clickControl(t, tt, "返回批量编辑")
	tt.Advance(time.Second)
	clickControl(t, tt, "批量补全…")
	tt.Advance(time.Second)
	clickControl(t, tt, "返回批量编辑")
	tt.Advance(time.Second)
	clickControl(t, tt, "预览差异")
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	tt.Advance(time.Second)
	clickControl(t, tt, "返回调整")
	tt.Advance(time.Second)
	if v := a.batch.Peek(); v == nil || v.form == nil || !v.form.empty || v.form.text["LABEL"] != "晴空唱片" || len(a.drafts) != 0 {
		t.Fatal("lost changes after returning")
	}
}

func TestWorkbenchRuleChoices(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyH)
	tt.Advance(time.Second)
	clickControl(t, tt, "拆分流派并去重")
	eventually(t, tt, func() bool { return tt.HasText("多值去重") })
	clickControl(t, tt, "全部停用")
	if tt.Checked("启用操作 1") || tt.Checked("启用操作 2") {
		t.Fatal("steps not disabled")
	}
	clickControl(t, tt, "全部启用")
	if !tt.Checked("启用操作 1") || !tt.Checked("启用操作 2") {
		t.Fatal("steps not enabled")
	}
	clickControl(t, tt, "存为预设")
	if err := tt.Focus("预设名称"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("清理流派")
	clickControl(t, tt, "保存预设")
	eventually(t, tt, func() bool { return len(a.work.config.Saved) == 1 })
	clickControl(t, tt, "撤销载入预设")
	eventually(t, tt, func() bool { return tt.HasText("复制填空") })
	tt.Key(ui.Cmd, ui.KeyEnter)
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
	p := a.plan.Peek()
	a.c.Post(func() { p.choose(0, false); p.toggleField("ALBUMARTIST", true) })
	tt.Frame()
	if ui.Untrack(p.selectedCount) != 0 {
		t.Fatal("field exclusion ignored")
	}
	a.c.Post(func() { p.toggleField("ALBUMARTIST", false) })
	tt.Frame()
	if ui.Untrack(p.selectedCount) != 2 || p.rows[0].selected {
		t.Fatal("restoring fields reselected a track")
	}
	if len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked())
	}
}
func TestWorkbenchSingleReview(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	id := a.active.Peek()
	p, err := (organize.Rules{Steps: []organize.Action{{Field: "GENRE", Op: "clear"}, {Field: "ALBUM", Op: "set", From: "合集"}}}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	a.c.Post(func() { a.preparePlan(planOptions{mode: actionsMode, ids: []int64{id}, rules: p}) })
	eventually(t, tt, func() bool { return a.plan.Peek() != nil && textSeen(tt, "核对标签修改") })
	tt.Advance(time.Second)
	if ui.Untrack(a.plan.Peek().selectedCount) > 0 {
		t.Fatal("clear was preselected")
	}
	clickControl(t, tt, "全选字段")
	tt.Advance(time.Second)
	if a.prompt.Peek() == nil || tt.Checked("全选字段") {
		t.Fatal("clearing a field needs confirmation")
	}
	clickControl(t, tt, "勾选全部字段")
	tt.Advance(time.Second)
	if !tt.Checked("保留修改 流派") || !tt.Checked("保留修改 专辑") {
		t.Fatal("select all did not update the single-song review")
	}
	clickControl(t, tt, "全选字段")
	clickControl(t, tt, "保留修改 专辑")
	clickControl(t, tt, "暂存所选")
	eventually(t, tt, func() bool { return len(a.drafts) == 1 })
	if v := a.drafts[id].patch.Tags; len(v) != 1 || v.First("ALBUM") != "合集" {
		t.Fatal("also cleared genre", v)
	}
}

func TestWorkbenchClearAndCredits(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	ids := a.ids.Peek().All()
	start := func(action organize.Action) {
		p, err := (organize.Rules{Steps: []organize.Action{action}}).Compile()
		if err != nil {
			t.Fatal(err)
		}
		a.c.Post(func() { a.preparePlan(planOptions{mode: actionsMode, ids: ids[:2], rules: p}) })
		eventually(t, tt, func() bool { return a.plan.Peek() != nil && !a.writing.Peek() })
		tt.Advance(time.Second)
		clickControl(t, tt, "勾选可用项")
		if ui.Untrack(a.plan.Peek().selectedCount) != 0 {
			t.Fatal("unsafe proposal auto-selected")
		}
	}
	start(organize.Action{Field: "ALBUMARTIST", Op: "copyEmpty", From: "ARTIST"})
	clickControl(t, tt, "待核对 2")
	if !textSeen(tt, "无法确认选中整碟") {
		t.Fatal(tt.Texts())
	}
	clickControl(t, tt, "取消")
	start(organize.Action{Field: "GENRE", Op: "clear"})
	clickControl(t, tt, "核对清除项")
	tt.Advance(time.Second)
	if len(a.drafts) > 0 || ui.Untrack(a.plan.Peek().selectedCount) != 0 {
		t.Fatal("did not wait for explicit confirmation")
	}
	clickControl(t, tt, "勾选清除项")
	clickControl(t, tt, "暂存所选")
	eventually(t, tt, func() bool { return a.plan.Peek() == nil && len(a.drafts) == 2 })
	for _, d := range a.drafts {
		if vs, ok := d.patch.Tags["GENRE"]; !ok || len(vs) > 0 {
			t.Fatal("not cleared", d)
		}
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	eventually(t, tt, func() bool { return len(a.drafts) == 0 })
}
func TestWorkbenchReportRetry(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	ids := a.ids.Peek().All()
	stats := library.BatchStats{Started: 79, Done: 3, Total: 3, Failed: 2, Skipped: 1}
	if err := a.db.SaveOutcomes(t.Context(), stats, []library.Outcome{{ID: ids[0], State: library.Failed}, {ID: ids[1], State: library.Skipped}, {ID: ids[2], State: library.Failed}}); err != nil {
		t.Fatal(err)
	}
	a.c.Post(a.reopenReport)
	eventually(t, tt, func() bool { return a.report.Peek() != nil })
	tt.Advance(time.Second)
	clickControl(t, tt, "失败  2")
	clickControl(t, tt, "选中这组曲目")
	eventually(t, tt, func() bool { return a.report.Peek() == nil && !a.querying.Peek() && ui.Untrack(a.numChecked) == 2 })
	if a.ids.Peek().Index(ids[1]) >= 0 || len(a.drafts) != 0 || a.writing.Peek() {
		t.Fatal("wrong retry scope or automatic mutation")
	}
}
func TestWorkbenchCoverSharing(t *testing.T) {
	b, err := assets.ReadFile("assets/sleeve.webp")
	if err != nil {
		t.Fatal(err)
	}
	j := &artworkJob{artworkSettings: artworkSettings{adjust: artwork.Adjustments{Longest: 200, Format: "jpeg"}}}
	budget := 10 << 20
	r := media.Record{Cover: b, Summary: media.Summary{HasCover: true}}
	p, _, err := j.propose(t.Context(), r, &budget)
	if err != nil || !p.ChangeCover || len(p.Cover) == 0 {
		t.Fatal(err)
	}
	r.Cover = bytes.Clone(b)
	q, _, err := j.propose(t.Context(), r, &budget)
	if err != nil || &p.Cover[0] != &q.Cover[0] || budget != 10<<20-len(p.Cover) {
		t.Fatal("album artwork not shared", err)
	}
	j = &artworkJob{artworkSettings: artworkSettings{input: &artInput{"same.jpg", q.Cover}, empty: true}}
	if v, _, err := j.propose(t.Context(), r, &budget); err != nil || !v.Empty() {
		t.Fatal("overwrote cover", err)
	}
	if v, _, err := j.propose(t.Context(), media.Record{}, &budget); err != nil || !bytes.Equal(q.Cover, v.Cover) {
		t.Fatal("failed to fill", err)
	}
}
func TestWorkbenchDuplicateCover(t *testing.T) {
	a, tt := albumWorkbench(t, 1)
	e := a.current.Peek()
	clickControl(t, tt, "封面")
	eventually(t, tt, func() bool { return e.cover.Peek() != nil && tt.HasText("管理多图") })
	tt.Advance(time.Second)
	clickControl(t, tt, "移除")
	eventually(t, tt, func() bool { return len(a.drafts) == 1 })
	d := a.drafts[e.record.ID]
	if len(d.patch.Pictures) != 1 || d.patch.Pictures[0].Kind != 4 || !bytes.Equal(d.patch.Cover, e.record.Cover) {
		t.Fatal("wrong remaining image")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && len(a.drafts) == 0 && a.current.Peek() != nil })
	r, err := media.Read(e.record.Path)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := media.ReadPictures(t.Context(), r)
	if err != nil || !ps.Equal(d.patch.Pictures) {
		t.Fatal("same image bytes caused false removal failure", err)
	}
}

func TestWorkbenchGalleryDrop(t *testing.T) {
	a, tt := albumWorkbench(t, 1)
	e := a.current.Peek()
	data := e.art()
	path := t.TempDir() + "/page.jpg"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	a.c.Post(func() { a.work.pictures.Set(e) })
	eventually(t, tt, func() bool { return textSeen(tt, "共 2 张") })
	a.c.Post(func() { a.importPaths([]string{path, path}) })
	eventually(t, tt, func() bool { return textSeen(tt, "共 4 张") })
	if len(a.drafts) != 0 {
		t.Fatal("drop changed files or drafts before confirmation")
	}
	clickControl(t, tt, "暂存图片")
	if d := a.drafts[e.record.ID]; len(d.patch.Pictures) != 4 || d.patch.Pictures[2].Kind != 6 || d.patch.Pictures[3].Kind != 5 {
		t.Fatal("wrong new gallery")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && len(a.drafts) == 0 && a.current.Peek() != nil })
	r, err := media.Read(e.record.Path)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := media.ReadPictures(t.Context(), r)
	if err != nil || len(ps) != 4 {
		t.Fatal(err, len(ps))
	}
}
