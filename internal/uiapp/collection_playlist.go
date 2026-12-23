package uiapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo"
	"meikotag/internal/library"
	"meikotag/internal/organize"
)

func (a *App) upgradePlaylist(v *collectionView) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择要迁移的本地歌单", Filters: []mygo.FileFilter{{Name: "本地歌单", Extensions: library.PlaylistExtensions()}}})
	if err != nil {
		a.notice(err)
		return
	}
	if len(paths) == 0 {
		return
	}
	a.runPlaylistCopy(v, paths[0], nil)
}
func (a *App) runPlaylistCopy(v *collectionView, path string, plan *library.PlaylistCopy) {
	if !a.canWrite() {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.organizer.Set(nil)
	a.writing.Set(true)
	a.jobCancel = cancel
	a.status.Set("正在核对歌单与文件…")
	report := v.report
	go func() {
		defer cancel()
		var err error
		save := plan != nil
		if save {
			err = plan.Export(ctx)
		} else {
			rows := report.rows[organize.Reliable]
			pairs := make([]library.UpgradePair, 0, len(rows))
			for _, i := range rows {
				song := report.findings[i].Members
				pairs = append(pairs, library.UpgradePair{Old: report.songs[song[1]].Summary, New: report.songs[song[0]].Summary})
			}
			plan, err = library.PlanPlaylistCopy(ctx, path, pairs)
			if ctx.Err() != nil {
				err = ctx.Err()
			}
		}
		a.c.Post(func() {
			a.jobCancel = nil
			a.writing.Set(false)
			a.status.Set("")
			if a.ctx.Err() != nil {
				return
			}
			a.showCollection(v)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					a.notice(err)
				}
				return
			}
			if save {
				a.c.Toast("已另存 " + filepath.Base(plan.Output))
				return
			}
			a.ask("另存新版歌单？", fmt.Sprintf("按全部可靠配对更新 %d 处歌曲路径，与暂存标签的选择无关。原歌单不变，不覆盖已有文件。\n%s", plan.Entries, plan.Output), "另存副本", func() { a.runPlaylistCopy(v, path, plan) })
		})
	}()
}
