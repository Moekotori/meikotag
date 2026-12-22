package uiapp

import (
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
		value := ui.NewSignal(fieldText(key, e.values(key)))
		close := func() {
			if a.cell.Peek() == target {
				a.cell.Set(cellTarget{})
			}
		}
		submit := func() {
			if a.current.Peek() != e || a.cell.Peek() != target || a.writing.Peek() {
				return
			}
			p := media.Patch{Tags: media.Tags{key: fieldValues(key, value.Peek())}}
			if err := p.Validate(); err != nil {
				a.notice(err)
				return
			}
			a.apply(e, p)
			close()
			if a.list != nil && a.list.Valid() {
				a.list.Focus()
			}
		}
		input := ui.TextInput(value).OnSubmit(submit).Label("列表编辑"+fieldName(key)).Style(fieldStyle, width, s.Height(24), s.Padding(1, 5), s.FontSize(13)).
			OnShortcut(0, ui.KeyEscape, close).OnFocus(func(on bool) {
			if !on {
				close()
			}
		})
		a.c.Post(func() {
			if input.Valid() && a.cell.Peek() == target {
				input.Focus()
			}
		})
	})
}
