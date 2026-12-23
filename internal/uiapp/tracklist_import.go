package uiapp

import (
	"errors"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/boundedfile"
	"meikotag/internal/charset"
)

// Import into the same editable text area as a paste. A late read must
// never replace a newer edit, selection or freshly opened dialog.
func (a *App) tracklistImport(w *organizer, text *ui.Signal[string]) {
	var request int
	load := func(hint string) {
		path := a.chooseFile("打开曲目表", []string{"cue", "csv", "tsv", "txt", "md"})
		if path == "" {
			return
		}
		request++
		seq, old := request, text.Peek()
		go func() {
			const limit = 1 << 20
			data, err := boundedfile.Read(a.ctx, path, limit)
			var format charset.Format
			if err == nil {
				data, format, err = charset.Decode(data, hint, limit)
			}
			if errors.Is(err, boundedfile.ErrTooLarge) || errors.Is(err, charset.ErrTooLarge) {
				err = errors.New("曲目表及解码后的文字均不能超过 1 MiB")
			}
			a.c.Post(func() {
				if a.organizer.Peek() != w || request != seq {
					return
				}
				if err != nil {
					a.notice(err)
					return
				}
				if text.Peek() != old {
					a.c.Toast("曲目表已有新输入，已保留当前文字")
					return
				}
				text.Set(string(data))
				a.c.Toast(filepath.Base(path) + "  ·  " + format.Name)
			})
		}()
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("可粘贴曲目和署名，或读取 CUE、CSV、TSV 和文本。").Style(caption, grow, s.MaxLines(2))
		action("folder-open", "打开曲目表", button, func() { load("") }).Style(smallStyle)
		action("", "按编码打开", ghost, nil).Style(smallStyle).Menu(func(m *ui.Menu) { encodingMenu(m, load) })
	})
}
