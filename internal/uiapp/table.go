package uiapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
)

func (a *App) tableMenu(m *ui.Menu) {
	m.Item("导入至草稿…").Subtitle("按 ECHO ID 和文件名核对，空单元格保留原值").OnClick(func() {
		a.tableFile(a.chooseFile("选择 ECHO 标签表", []string{"tsv", "csv"}), false, false)
	})
	m.Item("导出标签…").OnClick(func() { a.tableFile("", true, false) })
	m.Item("导出标签和歌词…").OnClick(func() { a.tableFile("", true, true) })
}
func saveTSV(path string, data []byte) error {
	if !strings.EqualFold(filepath.Ext(path), ".tsv") {
		return errors.New("请保留 .tsv 扩展名")
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".meikotag-table-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(data)
	if e == nil {
		e = tmp.Sync()
	}
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(tmp.Name(), path)
}
func (a *App) tableFile(path string, export, withLyrics bool) {
	if !a.canWrite() || !export && path == "" {
		return
	}
	ids := a.selectedIDs()
	if len(ids) < 1 || len(ids) > echo.MaxRows {
		a.c.Toast("请先选择 1 至 200 首曲目，符合 ECHO 单份表格上限")
		return
	}
	pending := map[int64]library.TableChange{}
	for _, id := range ids {
		if d, ok := a.drafts[id]; ok {
			if !export {
				a.c.Toast("请先保存或撤销所选曲目已有的草稿")
				return
			}
			p := d.patch
			p.Tags = p.Tags.Copy()
			pending[id] = library.TableChange{ID: id, Stamp: d.stamp, Revision: d.revision, Patch: p}
		}
	}
	if export {
		name, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出 ECHO 标签表", DefaultPath: "MeikoTag.tsv", Filters: []mygo.FileFilter{{Name: "ECHO 标签表", Extensions: []string{"tsv"}}}})
		if err != nil || name == "" {
			a.notice(err)
			return
		}
		path = name
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在核对 ECHO 标签表…")
	go func() {
		defer cancel()
		var changes []library.TableChange
		targets, err := a.db.Targets(ctx, ids)
		if err == nil && export {
			var b []byte
			b, err = a.db.ExportTable(ctx, targets, pending, withLyrics)
			if err == nil && ctx.Err() == nil {
				err = saveTSV(path, b)
			}
		} else if err == nil {
			var rows []echo.TableRow
			rows, err = echo.ReadTable(path)
			if err == nil {
				changes, err = a.db.StageTable(ctx, targets, rows)
			}
		}
		if err == nil {
			err = ctx.Err()
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if err != nil {
				a.notice(err)
				return
			}
			if export {
				a.c.Toast(fmt.Sprintf("已导出 %d 首 · %s", len(targets), filepath.Base(path)))
				return
			}
			if len(changes) == 0 {
				a.c.Toast("所选文件与表格没有差异")
				return
			}
			for _, c := range changes {
				a.drafts[c.ID] = draft{stamp: c.Stamp, revision: c.Revision, patch: c.Patch}
				a.dirty.Add(c.ID)
			}
			a.clearChecks()
			a.search.Set("")
			a.filter.Set("dirty")
			if a.active.Peek() == changes[0].ID {
				a.load(changes[0].ID)
			} else {
				a.active.Set(changes[0].ID)
			}
			a.refresh(0, true)
			a.c.Toast(fmt.Sprintf("已将 %d 首的差异载入草稿，保存前可逐项检查", len(changes)))
		})
	}()
}
