package uiapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func TestFilteredPlanSelection(t *testing.T) {
	a, tt := albumWorkbench(t, 3)
	p := &reviewPlan{
		opt: planOptions{mode: actionsMode}, rows: make([]planFile, 32),
		focus: ui.NewSignal(0), rev: ui.NewSignal(0), editing: ui.NewSignal(0), onlyProblems: ui.NewSignal(false),
	}
	for i := range p.rows {
		p.rows[i].original = a.current.Peek().record
		p.rows[i].proposal.Tags = media.Tags{"TITLE": {"New title"}}
		if i > 0 {
			p.rows[i].caution = "请核对署名"
		}
	}
	p.rows[0].selected = true
	p.rows[1].problem = "无法读取"
	a.c.Post(func() { a.plan.Set(p) })
	tt.Advance(time.Second)
	clickControl(t, tt, "待核对 31")
	clickControl(t, tt, "全选当前筛选结果")
	tt.Advance(time.Second)
	if a.prompt.Peek() == nil || ui.Untrack(p.selectedCount) != 1 {
		t.Fatal("review items were selected before confirmation")
	}
	clickControl(t, tt, "取消")
	tt.Advance(time.Second)
	if tt.Checked("全选当前筛选结果") || ui.Untrack(p.selectedCount) != 1 {
		t.Fatal("cancelling the prompt changed the selection")
	}
	clickControl(t, tt, "全选当前筛选结果")
	tt.Advance(time.Second)
	clickControl(t, tt, "确认勾选")
	tt.Advance(time.Second)
	if !tt.Checked("全选当前筛选结果") || ui.Untrack(p.selectedCount) != 31 || p.rows[1].selected || !p.rows[31].selected {
		t.Fatal("filtered selection must include offscreen rows and skip failed rows")
	}
	clickControl(t, tt, "全选当前筛选结果")
	if ui.Untrack(p.selectedCount) != 1 || !p.rows[0].selected {
		t.Fatal("filtered deselection changed a hidden row")
	}
}

func TestPlanFieldSelection(t *testing.T) {
	p := &reviewPlan{rows: make([]planFile, 2), rev: ui.NewSignal(0)}
	r := &p.rows[0]
	r.proposal = media.Patch{ChangeCover: true, Tags: media.Tags{"TITLE": {"Song"}}}
	p.chooseFields(0, []string{coverChange}, false)
	if !r.ready() || r.patch().ChangeCover {
		t.Fatal("omitting cover suppressed text")
	}
	keys := []string{"TITLE", coverChange}
	p.chooseFields(0, keys, false)
	p.chooseFields(0, keys, true)
	if !r.selected || !r.patch().ChangeCover || r.patch().Tags.First("TITLE") != "Song" || p.rows[1].selected {
		t.Fatal("wrong scope for field selection")
	}
	p.links = []organize.Link{{Index: 0}, {Index: 1}}
	p.chooseFields(0, keys, false)
	p.chooseFields(0, keys, true)
	if r.selected || p.selectableRow(0) {
		t.Fatal("untrusted pairing needs an explicit row selection")
	}
	r.gainTargets = map[string]string{"REPLAYGAIN_TRACK_GAIN": "R128_TRACK_GAIN"}
	r.proposal = media.Patch{Tags: media.Tags{"REPLAYGAIN_TRACK_GAIN": nil, "R128_TRACK_GAIN": {"-512"}}}
	p.chooseFields(0, []string{"R128_TRACK_GAIN"}, false)
	if r.ready() || !r.patch().Empty() {
		t.Fatal("removal of old gain must depend on the new gain")
	}
	p.chooseFields(0, []string{"REPLAYGAIN_TRACK_GAIN"}, true)
	if len(r.patch().Tags) != 2 {
		t.Fatal("selecting the old gain removal must restore the new gain")
	}
}
