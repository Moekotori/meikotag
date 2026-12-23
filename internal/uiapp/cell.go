package uiapp

import (
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

type cellTarget struct {
	id  int64
	key string
}

func (e *editor) externalArt() bool {
	return !e.patch.ChangeCover && !e.record.HasCover && len(e.record.Cover) == 0 && len(e.external.Data) > 0
}

// The first click can still be loading the record. Never edit the display
// fallback (filename, ECHO title or joined artist/album) as a real tag.
func (a *App) cellView(id int64, key string, hits map[string]ui.Element, width s.Attr, display func() ui.Element) {
	target := cellTarget{id, key}
	ui.DynamicOn(func() *editor {
		if a.cell.Get() == target && a.active.Get() == id && !a.writing.Get() {
			if e := a.current.Get(); e != nil && e.record.ID == id {
				return e
			}
		}
		return nil
	}, func(e *editor) {
		if e == nil {
			hits[key] = display()
			return
		}
		original := fieldText(key, e.values(key))
		value := ui.NewSignal(original)
		close := func() {
			if a.cell.Peek() == target {
				a.cell.Set(cellTarget{})
			}
		}
		finish := func() {
			close()
			if a.list != nil && a.list.Valid() {
				a.list.Focus()
			}
		}
		submit := func(then func()) {
			if a.current.Peek() != e || a.active.Peek() != id || a.cell.Peek() != target || a.writing.Peek() {
				return
			}
			if value.Peek() != original {
				p := media.Patch{Tags: media.Tags{key: fieldValues(key, value.Peek())}}
				if err := p.Validate(); err != nil {
					a.notice(err)
					return
				}
				a.apply(e, p)
			}
			finish()
			if then != nil {
				then()
			}
		}
		// Virtualization can dispose a row without a normal focus change.
		focused := false
		ui.OnCleanup(func() {
			if focused {
				a.submitCell = nil
			}
		})
		input := ui.TextInput(value).OnSubmit(func() { submit(nil) })
		input.OnShortcut(ui.Cmd|ui.Shift, ui.KeyV, func() { submit(func() { a.pasteCells(target) }) })
		input.Label("列表编辑"+fieldName(key)).Style(fieldStyle, width, s.Height(24), s.Padding(1, 5), s.FontSize(13)).
			OnShortcut(0, ui.KeyEscape, finish).
			OnShortcut(0, ui.KeyUp, func() { submit(func() { a.stepTrack(-1) }) }).
			OnShortcut(0, ui.KeyDown, func() { submit(func() { a.stepTrack(1) }) }).
			OnShortcut(0, ui.KeyTab, func() { submit(func() { a.nextCell(target, 1) }) }).
			OnShortcut(ui.Shift, ui.KeyTab, func() { submit(func() { a.nextCell(target, -1) }) }).
			OnFocus(func(on bool) {
				focused = on
				if on {
					a.submitCell = submit
				} else {
					a.submitCell = nil
					close()
				}
			})
		a.c.Post(func() {
			if input.Valid() && a.cell.Peek() == target {
				input.Focus()
				input.SetTextSelection(0, utf8.RuneCountInString(original))
			}
		})
	})
}

func (a *App) nextCell(from cellTarget, delta int) {
	keys := []string{"TITLE", "ARTIST"}
	if p := ui.Untrack(a.columnSlice); p.layout != nil {
		for _, key := range p.layout.keys[p.start:p.end] {
			if !strings.HasPrefix(key, "@") {
				keys = append(keys, key)
			}
		}
	} else if ui.Untrack(a.albumColumn) {
		keys = append(keys, "ALBUM")
	}
	if i := slices.Index(keys, from.key); i >= 0 && i+delta >= 0 && i+delta < len(keys) {
		a.cell.Set(cellTarget{from.id, keys[i+delta]})
	}
}
