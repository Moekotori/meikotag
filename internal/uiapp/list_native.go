//go:build meiko_native

package uiapp

import "github.com/egoist/mygo/ui"

func (a *App) trackList() *ui.ListElement[int64, int64] {
	return ui.IndexedList(a.ids, func(id int64) int64 { return id }, a.trackRow)
}
