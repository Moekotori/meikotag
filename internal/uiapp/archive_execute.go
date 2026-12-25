package uiapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) confirmArchive(w *organizer) {
	v := w.archive
	if !v.plan.Ready() || !a.canWrite() {
		return
	}
	confirm := "开始复制"
	detail := fmt.Sprintf("将 %d 首歌曲及关联文件复制到 %s。原件、原歌单和曲库路径保持不变。", len(v.rows), v.root)
	if v.move {
		confirm = "备份并移动"
		detail = fmt.Sprintf("将 %d 首歌曲移动到 %s，更新曲库路径和已列出的原歌单。保留共享封面，原件备份在各源目录的 .meikotag-backups 下。", len(v.rows), v.root)
	}
	a.ask("确认执行目录归档？", detail+" 不覆盖同名目标，不会把草稿写进文件。", confirm, func() {
		if a.organizer.Peek() == w {
			a.runArchive(w)
		}
	})
}
func (a *App) runArchive(w *organizer) {
	if !a.canWrite() || !w.archive.plan.Ready() {
		return
	}
	if w.archive.move {
		a.player.reset()
	}
	a.organizer.Set(nil)
	ctx, cancel := context.WithCancel(a.ctx)
	a.jobCancel = cancel
	a.writing.Set(true)
	a.status.Set("正在重新核对目录和文件身份…")
	v := w.archive
	go func() {
		defer cancel()
		var last time.Time
		progress := func(done, total int) {
			if done != total && time.Since(last) < 150*time.Millisecond {
				return
			}
			last = time.Now()
			a.c.Post(func() {
				if ctx.Err() == nil {
					a.status.Set(fmt.Sprintf("已核验归档副本 %d / %d", done, total))
				}
			})
		}
		err := a.journal.flush()
		if err == nil {
			err = a.db.ExecuteArchive(ctx, v.plan, progress)
		}
		a.c.Post(func() {
			a.writing.Set(false)
			a.jobCancel = nil
			a.status.Set("")
			if a.ctx.Err() != nil {
				return
			}
			if err != nil {
				var joined interface{ Unwrap() []error }
				if errors.Is(err, context.Canceled) && !errors.As(err, &joined) {
					a.c.Toast("已停止归档")
				} else {
					a.c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
				}
				next := *w
				next.archive = &archiveDisplay{move: v.move, root: v.root}
				a.organizer.Set(&next)
				return
			}
			verb := "复制"
			if v.move {
				verb = "移动"
				a.repathDrafts(w)
				a.refreshTo(0, false, a.active.Peek())
			}
			a.c.ToastAction(fmt.Sprintf("已%s %d 首及关联文件", verb, len(v.rows)), "查看位置", func() { mygo.Shell.ShowItemInFolder(v.rows[0].To) })
		})
	}()
}

// A move preserves track IDs and the contents of drafts. Keep projections
// used by search, undo and redo in step with the new path as well.
func (a *App) repathDrafts(w *organizer) {
	dest := make(map[int64]string, len(w.ids))
	for i, id := range w.ids {
		dest[id] = w.archive.rows[i].To
	}
	update := func(items changeset) {
		for id, d := range items {
			path, ok := dest[id]
			if !ok || d.view == nil {
				continue
			}
			view := *d.view
			view.Track.Path = path
			view.Track.FileKey = ""
			view.Track.CompanionKey = ""
			d.view = &view
			items[id] = d
		}
	}
	update(a.drafts)
	for _, steps := range [][]draftStep{a.past, a.future} {
		for _, step := range steps {
			update(step.before)
			update(step.after)
		}
	}
}
