package uiapp

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"path/filepath"
)

func (a *App) exportPlaylist() {
	if !a.canWrite() || a.querying.Peek() {
		return
	}
	set := a.selectionSnapshot(true)
	if set.n == 0 {
		a.c.Toast("请先选择曲目")
		return
	}
	seq := a.querySeq
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "按显示顺序导出相对路径歌单 · 另存新文件", DefaultPath: "MeikoTag.m3u8", Filters: []mygo.FileFilter{{Name: "UTF-8 歌单", Extensions: []string{"m3u8"}}}})
	if err != nil {
		a.notice(err)
		return
	}
	if path == "" {
		return
	}
	if seq != a.querySeq || a.querying.Peek() {
		a.c.Toast("列表顺序已变化，请重新导出")
		return
	}
	if filepath.Ext(path) == "" {
		path += ".m3u8"
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在核对并导出相对路径歌单…")
	go func() {
		defer cancel()
		err := a.db.ExportPlaylist(ctx, path, set.ids, set.n)
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if err != nil {
				a.notice(err)
				return
			}
			a.c.Toast(fmt.Sprintf("已按列表顺序导出 %d 首 · %s", set.n, filepath.Base(path)))
		})
	}()
}
