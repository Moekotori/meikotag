package uiapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/match"
)

type echoCompletion struct {
	scope  *resultScope
	single int64
}

// CompleteEchoSelection is set before the first window frame, exclusively for
// explicit ECHO requests. Normal file drops and CLI launches keep their behavior.
func (a *App) CompleteEchoSelection(err error, output *os.File) {
	if err != nil {
		a.initErr = err
		a.args = nil
		return
	}
	a.completion = &echoCompletion{}
	if output != nil {
		a.echoSaves = &echoReceipts{output: output, indices: make(map[string]int, len(a.args))}
		for i, path := range a.args {
			a.echoSaves.indices[filepath.Clean(echo.Canonical(path))] = i
		}
	}
}

// The immutable map is shared by the bounded save workers. Each receipt is
// one atomic pipe write. A closed ECHO window never invalidates a media save.
type echoReceipts struct {
	output  *os.File
	indices map[string]int
}

// Enable notifications for stand-alone launches and for edits outside the
// original selection. The file is created lazily by the first successful save.
func (a *App) EnableEchoNotifications() {
	a.echoJournal = echo.NewSaveJournal()
}

func (a *App) CloseEchoNotifications() {
	a.echoJournal.Close()
}

func (a *App) notifyEchoSaved(path string) {
	if r := a.echoSaves; r != nil {
		if index, ok := r.indices[filepath.Clean(echo.Canonical(path))]; ok {
			if _, err := fmt.Fprintf(r.output, "ECHO-SAVED %d\n", index); err == nil {
				return
			}
		}
	}
	// Do not turn a failed notification into a failed media save.
	if err := a.echoJournal.Record(path); err != nil {
		fmt.Fprintln(os.Stderr, "MeikoTag: ECHO 保存通知失败", err)
	}
}

func (a *App) openEchoSelection() {
	ctx, cancel := context.WithCancel(a.ctx)
	a.scanCancel = cancel
	a.scanning.Set(true)
	a.status.Set("正在载入 ECHO 选曲…")
	paths := a.args
	a.args = nil
	go func() {
		ids, opened, rhythm, err := a.db.OpenEchoSelection(ctx, paths, func(p library.Progress) {
			a.c.Post(func() {
				if ctx.Err() == nil {
					a.status.Set(fmt.Sprintf("正在载入 ECHO 选曲 · %d / %d", p.Seen, len(paths)))
				}
			})
		})
		a.c.Post(func() {
			defer cancel()
			a.scanning.Set(false)
			a.status.Set("")
			if err != nil || ctx.Err() != nil {
				a.completion = nil
				a.notice(err)
				a.refresh(0, false)
				return
			}
			scope := &resultScope{ids: ids, label: "ECHO 选曲 · " + count(ids.Len()) + " 首"}
			a.work.scope.Set(scope)
			a.completion.scope = scope
			if rhythm {
				a.rhythmID = ids.At(0)
				a.tab.Set("lyrics")
			}
			a.refreshAndOpen(0, true, ids.At(0), opened)
		})
	}()
}

func (a *App) prepareEchoCompletion(scope *resultScope, ids library.Order) {
	request := a.completion
	if request == nil || request.scope == nil || request.single != 0 {
		return
	}
	if scope != request.scope || ids.Len() != scope.ids.Len() || ids.Len() == 0 {
		a.completion = nil
		a.c.Toast("选曲范围已变化，请重新选择要补全的歌曲")
		return
	}
	if ids.Len() == 1 {
		request.single = ids.At(0)
		return
	}
	a.completion = nil
	a.clearChecks()
	a.multi.Set(true)
	a.selectAll.Set(true)
	a.batchMatch(match.All)
}
