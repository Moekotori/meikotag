package uiapp

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"meikotag/internal/lyrics"
)

func (d *lyricDesk) saveEcho(markSaved bool) {
	if len(d.invalid) > 0 {
		d.a.c.Toast("请先修正标红的时间")
		return
	}
	rev := d.revision
	d.a.saveEchoParts(d.sourcePath(), d.book, markSaved, func() {
		if markSaved && d.file != nil && d.a.studio.Peek() == d && d.revision == rev {
			d.file.saved = rev
			d.clearSnapshot()
		}
	})
}
func (a *App) saveEchoParts(src string, b *lyrics.Sheet, asCopy bool, saved func()) {
	if !a.canWrite() {
		return
	}
	stem := strings.TrimSuffix(src, filepath.Ext(src))
	if strings.HasSuffix(strings.ToLower(stem), ".echo-lyrics") {
		stem = stem[:len(stem)-len(".echo-lyrics")]
	}
	if asCopy {
		stem += "-edited"
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出 ECHO 歌词 · 超出单份上限时分卷", DefaultPath: stem + ".echo-lyrics.json", Filters: []mygo.FileFilter{{Name: "ECHO 歌词", Extensions: []string{"echo-lyrics.json"}}}})
	if err != nil || path == "" {
		a.notice(err)
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在导出 ECHO 歌词…")
	snapshot := b.Frozen()
	go func() {
		defer cancel()
		dest, n, e := writeParts(ctx, path, ".echo-lyrics.json", snapshot.EchoParts)
		a.c.Post(func() {
			a.writing.Set(false)
			a.status.Set("")
			if e != nil {
				a.notice(e)
				return
			}
			if saved != nil {
				saved()
			}
			a.c.Toast(fmt.Sprintf("已导出 %d 份 ECHO 歌词 · %s", n, filepath.Base(dest)))
		})
	}()
}
