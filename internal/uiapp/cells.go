package uiapp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const cellsMode = "粘贴到标签列"
const splitMode = "智能拆分署名与版本"

func pastedRow(current media.Tags, keys, row []string, only, remove bool) (media.Patch, error) {
	values := media.Tags{}
	for j, key := range keys {
		if key == "" {
			continue
		}
		raw := row[j]
		prior := current[key]
		if len(prior) > 1 {
			// A scalar control cannot reconstruct separate values from its
			// display text. An unchanged copied cell needs no conversion.
			if only || raw == fieldText(key, prior) {
				continue
			}
			if !many(key) && (remove || strings.TrimSpace(raw) != "") {
				return media.Patch{}, fmt.Errorf("%s 有多个值，请先逐项核对", fieldName(key))
			}
		}
		cell := fieldValues(key, raw)
		if len(cell) != 0 || remove && !only {
			values[key] = cell
		}
	}
	return organize.CellPatch(current, values, only)
}

type cellGrid struct {
	rows                 [][]string
	columns              []*ui.Signal[string]
	skip                 []*ui.Signal[bool]
	header, empty, clear *ui.Signal[bool]
	order                int
}

func (a *App) editableColumns() []string {
	keys := []string{"TITLE", "ARTIST"}
	if layout := a.work.columns.Peek(); layout != nil {
		for _, key := range layout.keys {
			if !strings.HasPrefix(key, "@") {
				keys = append(keys, key)
			}
		}
	} else {
		keys = append(keys, "ALBUM", "ALBUMARTIST", "COMPOSER", "ARRANGER", "LYRICIST")
	}
	return keys
}

func (a *App) pasteCells(start cellTarget) {
	if !a.canWrite() || a.querying.Peek() {
		return
	}
	ids := a.ids.Peek()
	selection := a.selectionSnapshot(true)
	if start.id == 0 {
		start.id = a.active.Peek()
	}
	from := ids.Index(start.id)
	multi := a.multi.Peek()
	if from < 0 && !multi || multi && (selection.n < 1 || selection.n > organize.MaxCellRows) {
		a.c.Toast("请按显示顺序选择 1–2,000 首")
		return
	}
	text := a.c.Clipboard().Text()
	keys := a.editableColumns()
	if i := slices.Index(keys, start.key); i > 0 {
		keys = keys[i:]
	}
	seq := a.querySeq
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在读取剪贴板表格…")
	go func() {
		defer cancel()
		rows, err := organize.ParseCells(text)
		var target []int64
		if err == nil {
			if multi {
				target = slices.AppendSeq(make([]int64, 0, selection.n), selection.ids)
			} else {
				target = ids.Copy(from, min(ids.Len(), from+len(rows)))
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.jobCancel = nil
			a.writing.Set(false)
			a.status.Set("")
			if seq != a.querySeq || a.querying.Peek() {
				a.c.Toast("列表顺序已变化，请重新粘贴")
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			g := &cellGrid{rows: rows, header: ui.NewSignal(false), empty: ui.NewSignal(false), clear: ui.NewSignal(false), order: seq}
			for i := range rows[0] {
				key := ""
				if i < len(keys) {
					key = keys[i]
				}
				if key == "" {
					key = "COMMENT"
				}
				g.columns = append(g.columns, ui.NewSignal(key))
				g.skip = append(g.skip, ui.NewSignal(i >= len(keys)))
			}
			a.organizer.Set(&organizer{mode: cellsMode, ids: target, grid: g, spill: !multi})
		})
	}()
}

func (a *App) gridDialog(w *organizer, panel ui.Element) {
	g := w.grid
	panel.Style(s.Width(742), s.Height(575))
	rows := func() [][]string {
		if g.header.Peek() {
			return g.rows[1:]
		}
		return g.rows
	}
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Text(fmt.Sprintf("剪贴板 %d 行 × %d 列", len(g.rows), len(g.columns))).Style(subhead, grow)
		selectAllFlags("全部跳过", g.skip).Tooltip("勾选跳过所有列，取消勾选启用所有列")
		action("", "全部启用", ghost, func() { setFlags(g.skip, false) }).Style(smallStyle)
		ui.Checkbox(g.header, "首行为列名")
		action("table-2", "按首行映射", ghost, func() {
			g.header.Set(true)
			for i, v := range g.rows[0] {
				keys, e := organize.CellColumns([]string{v})
				if e != nil {
					g.skip[i].Set(true)
					continue
				}
				g.columns[i].Set(keys[0])
				g.skip[i].Set(false)
			}
		}).Style(smallStyle)
	})
	ui.Text(func() string {
		n := len(g.rows)
		if g.header.Get() {
			n--
		}
		if w.spill {
			return fmt.Sprintf("从指定曲目向下粘贴 %d 行，先核对顺序。超出列表时不会写入。", n)
		}
		return fmt.Sprintf("按列表显示顺序对应 %d 行，行数必须与勾选曲目数相同。", n)
	}).Style(caption)
	ui.ScrollView().Style(grow, s.Gap(8)).Children(func() {
		for i, k := range g.columns {
			lbl := fmt.Sprintf("第 %d 列", i+1)
			ui.Row().Style(s.Gap(9), s.Height(40), s.NoShrink(true)).Children(func() {
				ui.Text(lbl).Style(label, s.Width(60))
				fieldControl(k, false, lbl, s.Width(193))
				ui.Text(func() string {
					offset := 0
					if g.header.Get() {
						offset = 1
					}
					var sample []string
					for _, row := range g.rows[offset:min(len(g.rows), offset+3)] {
						sample = append(sample, first(row[i], "（空）"))
					}
					return strings.Join(sample, "  ·  ")
				}).Style(caption, grow, s.SingleLine(true))
				ui.Checkbox(g.skip[i], "跳过")
			})
		}
	})
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Checkbox(g.empty, "仅填空")
		ui.Checkbox(g.clear, "空单元格清除原值").Disabled(g.empty.Get)
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("table-2", "预览粘贴", func() {
			if g.order != a.querySeq || a.querying.Peek() {
				a.c.Toast("列表顺序已变化，请重新粘贴")
				return
			}
			input := rows()
			if len(input) == 0 || len(input) > organize.MaxCellRows || len(w.ids) < len(input) || !w.spill && len(input) != len(w.ids) {
				a.c.Toast("表格行数与选区不符，请核对表头和选区")
				return
			}
			names := make([]string, len(g.columns))
			for i, v := range g.columns {
				if !g.skip[i].Peek() {
					names[i] = v.Peek()
				}
			}
			keys, err := organize.CellColumns(names)
			if err != nil {
				a.notice(err)
				return
			}
			only, remove := g.empty.Peek(), g.clear.Peek()
			op := func(i int, r media.Record) (media.Patch, string, error) {
				p, err := pastedRow(r.Tags, keys, input[i], only, remove)
				return p, fmt.Sprintf("表格第 %d 行", i+1), err
			}
			a.organizer.Set(nil)
			a.preparePlan(planOptions{ids: w.ids[:len(input)], mode: actionsMode, textOp: op, returnTo: w})
		}, nil)
	})
}
