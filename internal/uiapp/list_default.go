//go:build !meiko_native

package uiapp

import "github.com/egoist/mygo/ui"

// Unmodified MyGo expects a slice. The Windows build has an indexed list.
func (a *App) trackList() *ui.ListElement[int64, int64] {
	items := ui.NewMemoFunc(func() []int64 { return a.ids.Get().All() }, nil)
	return ui.List(items, func(id int64) int64 { return id }, a.trackRow)
}
