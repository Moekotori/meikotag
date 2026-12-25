package uiapp

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type openingProgress struct {
	title       string
	done, total int
	sorting     bool
}

// A new query supersedes all progress from the previous one, including
// callbacks already queued on the window thread.
func (a *App) openingReporter(ctx context.Context, seq int, title string, sorting bool) func(int, int) {
	var last time.Time
	lastTotal := -1
	return func(done, total int) {
		if ctx.Err() != nil || total == lastTotal && done < total && time.Since(last) < 120*time.Millisecond {
			return
		}
		last, lastTotal = time.Now(), total
		a.c.Post(func() {
			if seq == a.querySeq && a.loading.Peek() && ctx.Err() == nil {
				a.opening.Set(openingProgress{title, done, total, sorting})
			}
		})
	}
}

func (a *App) openingView() {
	// Most indexes are ready by the second frame.
	slow := ui.NewSignal(false)
	ui.OnCleanup(a.c.After(180*time.Millisecond, func() { slow.Set(true) }))
	ui.Show(slow.Get, func() {
		ui.Column().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if a.scanning.Get() {
					return "正在导入曲目"
				}
				return first(a.opening.Get().title, "正在打开曲库")
			}).Style(subhead)
			ui.ProgressBar(func() float64 {
				p := a.opening.Get()
				if p.total == 0 || a.scanning.Get() {
					return -1
				}
				return float64(p.done) / float64(p.total)
			}).Style(s.Width(260), s.Height(5), s.TextColor(blue))
			ui.Show(func() bool { return !a.scanning.Get() && a.opening.Get().total > 0 }, func() {
				ui.Text(func() string {
					p := a.opening.Get()
					return count(p.done) + " / " + count(p.total) + " 首"
				}).Style(caption, figures)
			})
			ui.Show(func() bool { return !a.scanning.Get() && a.opening.Get().sorting }, func() {
				action("", "改用添加顺序", gentle, func() { a.sortBy("") })
			})
		})
	})
}

// OpeningIndex is only mounted while the background open is still pending.
func OpeningIndex() {
	c := ui.Current()
	slow := ui.NewSignal(false)
	ui.OnCleanup(c.After(180*time.Millisecond, func() { slow.Set(true) }))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Show(slow.Get, func() { ui.Spinner(); ui.Text("正在打开曲库…").Style(subhead) })
	})
}
