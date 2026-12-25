package uiapp

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The active editor is not a selection. Ctrl+A covers only the visible
// results, minus explicit exclusions. Never expand it into a list of all IDs.
func (a *App) checkedDrafts(yield func(int64) bool) {
	order, all := a.ids.Peek(), a.selectAll.Peek()
	n := a.checked.PeekLen()
	if len(a.drafts) == 0 || !all && n == 0 {
		return
	}
	if order.Indexed() || len(a.drafts) <= 2 || !all && n <= 2 {
		if !all && n < len(a.drafts) {
			for id := range a.checked.keys {
				if a.dirty.PeekHas(id) && !a.hiddenDrafts[id] && order.Index(id) >= 0 && !yield(id) {
					return
				}
			}
			return
		}
		for id := range a.drafts {
			if a.checked.PeekHas(id) != all && !a.hiddenDrafts[id] && order.Index(id) >= 0 && !yield(id) {
				return
			}
		}
		return
	}
	// A custom sort has no ID index. Intersect in one pass, never once per draft.
	for id := range order.Range(0, order.Len()) {
		if a.dirty.PeekHas(id) && a.checked.PeekHas(id) != all && !a.hiddenDrafts[id] && !yield(id) {
			return
		}
	}
}

func (a *App) checkedDraftCount() int {
	if a.dirty.Len() == 0 || a.numChecked() == 0 {
		return 0
	}
	a.ids.Get()
	a.epoch.Get()
	n := 0
	for range a.checkedDrafts {
		n++
	}
	return n
}

type draftConfirmation struct {
	selected        bool
	outside, hidden int
	revision        uint64
	checked         []int64 // Frozen subset for the alternative in Save All.
}

func (a *App) saveAll()      { a.confirmDrafts(false) }
func (a *App) saveSelected() { a.confirmDrafts(true) }

func (a *App) confirmDrafts(selected bool) {
	if len(a.drafts) == 0 || !a.canWrite() {
		return
	}
	if a.querying.Peek() {
		a.c.Toast("列表正在更新，请稍后确认保存范围")
		return
	}
	info := &draftConfirmation{selected: selected, revision: a.draftSeq}
	var ids []int64
	if selected {
		ids = slices.Collect(a.checkedDrafts)
	} else {
		ids = a.dirty.PeekKeys()
		ids = slices.DeleteFunc(ids, func(id int64) bool { return a.hiddenDrafts[id] })
		info.hidden = len(a.drafts) - len(ids)
		if n := ui.Untrack(a.numChecked); n > 0 {
			// Intersect only once, even for a custom sort without an ID index.
			checked := slices.AppendSeq(make([]int64, 0, min(len(ids), n)), a.checkedDrafts)
			info.outside = len(ids) - len(checked)
			if len(checked) > 0 && info.outside > 0 {
				slices.Sort(checked)
				info.checked = checked
			}
		}
	}
	if len(ids) == 0 {
		if info.hidden > 0 {
			a.c.Toast("只有已隐藏的音游草稿，请单独打开歌曲保存歌词")
		}
		return
	}
	slices.Sort(ids)
	a.batch.Set(&batchPanel{targets: sliceSet(ids), drafts: true, confirmation: info})
}

func (a *App) backupNote() {
	if a.backup.Peek() {
		ui.Text("保存时备份上一版").Style(caption)
	} else {
		ui.Text("备份已关闭，保存后无法恢复上一版。").Style(caption, s.TextColor(amber))
	}
}

func (a *App) draftDialog(p *batchPanel, panel ui.Element) {
	panel.Style(s.Width(475))
	info := p.confirmation
	if len(info.checked) > 0 {
		panel.Style(s.Width(565), s.MaxWidth(s.Percent(94)))
	}
	title, save := "保存全部草稿", "保存全部 "+count(p.targets.n)+" 首"
	if info.selected {
		title, save = "保存所选草稿", "保存所选 "+count(p.targets.n)+" 首"
	}
	close := func() { a.batch.Set(nil) }
	dialogTitle("save-all", title, close)
	if info.outside > 0 {
		ui.Text("共 "+count(p.targets.n)+" 首，其中 "+count(info.outside)+" 首未勾选。").Style(subhead, s.TextColor(amber))
	} else {
		ui.Text(count(p.targets.n) + " 首歌曲有未保存的更改").Style(subhead)
	}
	if info.hidden > 0 {
		ui.Text("另有 "+count(info.hidden)+" 首音游歌曲已隐藏，本次不会写入。").Style(caption, s.TextColor(amber))
	}
	a.backupNote()
	submit := func(targets trackSet, preview bool) {
		if a.batch.Peek() != p || !a.canWrite() {
			return
		}
		changed := a.querying.Peek() || a.draftSeq != info.revision || !info.selected && len(a.hiddenDrafts) != info.hidden
		if !changed && len(a.hiddenDrafts) > 0 {
			for id := range p.targets.ids {
				if a.hiddenDrafts[id] {
					changed = true
					break
				}
			}
		}
		if changed {
			close()
			a.c.Toast("草稿已变化，请重新确认保存范围")
			return
		}
		close()
		work := job{batchPanel: *p, backup: a.backup.Peek()}
		work.targets = targets
		if preview {
			a.previewBatch(work)
		} else {
			work.confirmation = nil
			a.runJob(work)
		}
	}
	ui.Row().Style(s.Gap(9), s.Justify(s.End)).Children(func() {
		preview := func() { submit(p.targets, true) }
		dialogSubmit(preview, nil)
		action("table-2", "预览差异", ghost, preview).Tooltip(keyText("预览差异  ·  Ctrl+Enter"))
		ui.Spacer()
		action("", "取消", button, close)
		if n := len(info.checked); n > 0 {
			action("", "只保存所选 "+count(n)+" 首", button, func() { submit(sliceSet(info.checked), false) })
		}
		action("save", save, primary, func() { submit(p.targets, false) })
	})
}
