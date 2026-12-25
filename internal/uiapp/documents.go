package uiapp

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

// DocumentLimit bounds requests from Finder and the Linux launcher while
// the index is opening or the user is still editing a different document.
const DocumentLimit = 10000

func (a *App) AddLaunchDocuments(paths []string) {
	n := min(len(paths), max(0, DocumentLimit-len(a.args)))
	a.args = append(a.args, paths[:n]...)
	a.documentOverflow = n < len(paths)
}

func (a *App) FocusDesktop() {
	if a.win != nil && a.ctx.Err() == nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Focus()
	}
}

func (a *App) documentsBusy() bool {
	return a.scanning.Get() || a.writing.Get() || a.studio.Get() != nil || a.openingLyric.Get() || a.dialogOpen()
}

func (a *App) watchDocuments() {
	if a.documentOverflow {
		a.c.Toast("一次最多打开 10,000 个文件，其余请分批添加")
	}
	if len(a.documents) > 0 {
		a.scheduleDocuments()
	}
	ui.Watch(a.documentsBusy, func(busy, _ bool) {
		if !busy && len(a.documents) > 0 {
			a.scheduleDocuments()
		}
	})
	ui.OnCleanup(func() {
		if a.flushDocuments != nil {
			a.flushDocuments()
		}
	})
}

func (a *App) OpenDocument(path string) {
	if path == "" || a.ctx.Err() != nil {
		return
	}
	if len(a.documents) >= DocumentLimit {
		if a.c != nil && !a.documentOverflow {
			a.c.Toast("一次最多打开 10,000 个文件，其余请分批添加")
		}
		a.documentOverflow = true
		return
	}
	a.documents = append(a.documents, path)
	if a.c != nil {
		a.scheduleDocuments()
	}
}

// Desktop lyric documents have their own editor. Only explicit drag/drop
// may assign a lyric to the currently selected audio track.
func (a *App) openLaunchSources(paths []string) {
	if len(paths) == 0 {
		return
	}
	i := slices.IndexFunc(paths, lyrics.Supported)
	if i < 0 {
		a.importSources(paths, true)
		return
	}
	// A launch can mix audio and independent lyrics. Keep file order and
	// batch successive audio paths without copying the remaining queue.
	n := max(1, i)
	if len(paths) > n {
		if len(a.documents) == 0 {
			a.documents = paths[n:]
		} else {
			a.documents = slices.Concat(paths[n:], a.documents)
		}
		a.scheduleDocuments()
	}
	if i == 0 {
		a.openLyricFile(paths[0])
	} else {
		a.importSources(paths[:i], true)
	}
}

func (a *App) scheduleDocuments() {
	if a.flushDocuments != nil {
		return
	}
	a.flushDocuments = a.c.After(60*time.Millisecond, func() {
		a.flushDocuments = nil
		if a.ctx.Err() != nil || len(a.documents) == 0 {
			return
		}
		a.FocusDesktop()
		if a.documentsBusy() {
			if a.studio.Peek() != nil {
				a.c.Toast("返回曲库后将打开所选文件")
			}
			return
		}
		paths := a.documents
		a.documents = nil
		a.documentOverflow = false
		if a.inSettings() {
			a.finishSettings()
		}
		if a.submitCell != nil {
			a.submitCell(func() { a.openLaunchSources(paths) })
			return
		}
		a.openLaunchSources(paths)
	})
}
