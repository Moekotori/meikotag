package uiapp

import "context"

func (a *App) repairIndexes() {
	if !a.canWrite() {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.writing.Set(true)
	a.status.Set("正在修复曲库索引…")
	a.jobCancel = cancel
	report := a.report.Peek()
	a.report.Set(nil)
	go func() {
		defer cancel()
		fixed := selection{blocks: make(map[int64]*selectionBlock)}
		if err := a.journal.flush(); err != nil {
			a.c.Post(func() { a.writing.Set(false); a.status.Set(""); a.jobCancel = nil; a.notice(err) })
			return
		}
		n, err := a.db.RepairIndexes(ctx, func(id int64) {
			if a.db.EditVersion(id) == 0 {
				fixed.recordID(id)
			}
		})
		remaining, countErr := a.db.PendingRepairs()
		a.c.Post(func() {
			if countErr == nil {
				a.repairCount = remaining
			}
			a.writing.Set(false)
			a.status.Set("")
			a.jobCancel = nil
			if n > 0 {
				a.pruneSaved(&fixed)
				a.draftSeq++
				for id := range a.drafts {
					if fixed.PeekHas(id) {
						a.replaceDraft(id, draft{})
					}
				}
				a.refresh(0, false)
				if id := a.active.Peek(); id != 0 {
					a.load(id)
				}
				a.c.Toast("已修复 " + count(n) + " 首歌曲的索引")
			}
			if err != nil {
				a.notice(err)
			} else if n == 0 {
				a.c.Toast("没有待修复的索引")
			}
			if report != nil {
				a.openReport(report.Started)
			}
		})
	}()
}
