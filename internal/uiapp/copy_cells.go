package uiapp

import (
	"context"
	"encoding/csv"
	"errors"
	"meikotag/internal/library"
	"meikotag/internal/media"
	"meikotag/internal/organize"
	"slices"
	"strings"
)

// Export in the selection's displayed order. Refuse a partial copy on
// unreadable files, changed ordering or a clipboard payload over the limit.
func (a *App) copyCells() {
	if !a.canWrite() || a.querying.Peek() {
		return
	}
	set := a.selectionSnapshot(true)
	if set.n == 0 || set.n > organize.MaxCellRows {
		a.c.Toast("请选取 1–2,000 首复制")
		return
	}
	keys := a.editableColumns()
	if a.work.columns.Peek() == nil {
		keys = keys[:3]
	}
	src := a.fieldSource()
	seq := a.querySeq
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在复制标签列…")
	go func() {
		defer cancel()
		ids := library.IDs(slices.AppendSeq(make([]int64, 0, set.n), set.ids))
		var buf strings.Builder
		out := csv.NewWriter(&buf)
		out.Comma = '\t'
		err := src.walk(ctx, ids, true, func(t media.Summary, tags media.Tags, e error) error {
			if e != nil {
				return e
			}
			if d := src.drafts[t.ID]; d.onDisk {
				full, e := readDraft(ctx, src.db, t.ID)
				if e != nil {
					return e
				}
				_, tags, e = mergedFields(t, tags, full)
				if e != nil {
					return e
				}
			}
			row := make([]string, len(keys))
			for i, k := range keys {
				row[i] = fieldText(k, tags[k])
			}
			if e = out.Write(row); e != nil {
				return e
			}
			out.Flush()
			if buf.Len() > 1<<20 {
				return errors.New("复制内容超过 1 MiB，请缩小选区")
			}
			return out.Error()
		})
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if err != nil {
				a.notice(err)
				return
			}
			if seq != a.querySeq {
				a.c.Toast("列表顺序已变化，请重新复制")
				return
			}
			a.c.Clipboard().SetText(buf.String())
			a.c.Toast("已复制 " + count(set.n) + " 行标签")
		})
	}()
}
