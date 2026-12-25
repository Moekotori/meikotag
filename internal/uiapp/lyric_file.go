package uiapp

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

// A separate lyric document never becomes a music library record.
// A reference audio file is opened for listening and can never be saved.
type lyricFile struct {
	path, encoding, raw string
	reference           *ui.Signal[*editor]
	saved               uint64
}

func (f *lyricFile) name() string { return filepath.Base(f.path) }
func (a *App) pickLyrics() {
	if path := a.chooseFile("单独编辑歌词文件", lyrics.Extensions); path != "" {
		a.openLyricFile(path)
	}
}
func (a *App) openLyricFile(path string) { a.openLyricFileAs(path, "") }

func (a *App) openLyricFileAs(path, encoding string) {
	if path == "" || a.writing.Peek() || a.studio.Peek() != nil || a.openingLyric.Peek() {
		return
	}
	a.openingLyric.Set(true)
	go func() {
		doc, err := lyrics.Open(path, encoding)
		if err == nil && doc.Alternative == nil {
			a.prepareLyricFile(path, doc)
			return
		}
		a.c.Post(func() {
			a.openingLyric.Set(false)
			if a.studio.Peek() != nil || a.writing.Peek() {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			a.chooseLyricEncoding(doc, func(chosen lyrics.Document) {
				a.openingLyric.Set(true)
				go a.prepareLyricFile(path, chosen)
			})
		})
	}()
}

// A short legacy file may be valid in two encodings. Both previews come
// from the same read, so a later selection cannot import a changed file.
func (a *App) chooseLyricEncoding(doc lyrics.Document, accept func(lyrics.Document)) {
	alt := doc.Alternative
	if alt == nil {
		accept(doc)
		return
	}
	if a.prompt.Peek() != nil {
		a.c.Toast("请先处理当前提示，再打开歌词")
		return
	}
	doc.Alternative = nil
	left, right := compareText(doc.Text, alt.Text)
	a.prompt.Set(&question{
		title: "选择歌词编码", detail: doc.Encoding + "  ·  " + left + "\n\n" + alt.Encoding + "  ·  " + right,
		confirm: doc.Encoding, run: func() { accept(doc) },
		alternative: alt.Encoding, chooseAlternative: func() { accept(*alt) },
	})
}

func (a *App) prepareLyricFile(path string, doc lyrics.Document) {
	b, err := lyrics.OpenSheet(media.Tags{lyrics.Main: {doc.Text}}, 0, lyrics.Main)
	fallback := err != nil
	if fallback {
		b, err = lyrics.OpenSheet(nil, 0, lyrics.Main)
	}
	a.c.Post(func() {
		a.openingLyric.Set(false)
		if a.studio.Peek() != nil || a.writing.Peek() {
			return
		}
		if err != nil {
			a.notice(err)
			return
		}
		a.player.reset()
		d := newDesk(a, nil, b)
		d.file = &lyricFile{path: path, raw: doc.Text, encoding: doc.Encoding, reference: ui.NewSignal[*editor](nil)}
		d.reindex()
		if fallback {
			d.sourceOpen.Set(true)
			a.c.Toast("未能解析时间轴，可编辑源文后另存")
		}
		a.activateDesk(d)
	})
}
func (d *lyricDesk) sourcePath() string {
	if d.file != nil {
		return d.file.path
	}
	return d.e.record.Path
}
func (d *lyricDesk) leave() {
	d.clearSnapshot()
	if d.file != nil {
		d.a.player.reset()
	}
	a := d.a
	a.studio.Set(nil)
	a.c.Post(func() {
		if a.list == nil || !a.list.Valid() {
			return
		}
		if i := a.ids.Peek().Index(a.active.Peek()); i >= 0 {
			a.list.ScrollTo(i, s.Center)
		}
	})
}
func (d *lyricDesk) chooseAudio() {
	path := d.a.chooseFile("选择仅用于试听的音乐", media.Extensions)
	if path == "" {
		return
	}
	go func() {
		t, e := media.Probe(path)
		d.a.c.Post(func() {
			if d.a.studio.Peek() != d {
				return
			}
			if e != nil {
				d.a.notice(e)
				return
			}
			d.a.player.reset()
			d.file.reference.Set(&editor{record: media.Record{Summary: t}})
			d.book.Duration = t.Millis
			d.mark(false, false)
		})
	}()
}

func (d *lyricDesk) saveCopy(text, ext string, saved func()) {
	if len(d.invalid) > 0 {
		d.a.c.Toast("请先修正标红的时间")
		return
	}
	src := d.sourcePath()
	stem := lyrics.Stem(src)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.a.win, Title: "另存为 UTF-8 歌词", DefaultPath: stem + "-edited." + ext, Filters: []mygo.FileFilter{{Name: "歌词文件", Extensions: []string{ext}}}})
	if err != nil || path == "" {
		d.a.notice(err)
		return
	}
	d.a.exportLyricFile(path, text, saved)
}
func (d *lyricDesk) saveSeparate() { d.saveSeparateCopy(false) }

func (d *lyricDesk) saveSeparateCopy(leave bool) {
	if d.file == nil {
		return
	}
	rev := d.revision
	saved := func() {
		if d.a.studio.Peek() != d || d.revision != rev || len(d.invalid) > 0 {
			return
		}
		d.file.saved = rev
		if leave {
			d.leave()
		} else {
			d.clearSnapshot()
		}
	}
	if d.revision == 0 {
		ext := strings.TrimPrefix(d.file.path[len(lyrics.Stem(d.file.path)):], ".")
		if !lyrics.Writable(d.file.path) {
			ext = lyrics.Extension(lyrics.Detect(d.file.raw))
		}
		d.saveCopy(d.file.raw, ext, saved)
		return
	}
	kind := d.book.Mode
	if kind == lyrics.Separated {
		kind = "LRC"
		if d.book.Source == "纯文本" && len(d.order) == 0 {
			kind = "TXT"
		}
	}
	// Choose a format that carries every edited track when saving to a
	// single external file. Explicit conversions are available in Export.
	for _, c := range d.book.Cues {
		if c.AgentName != "" || c.Part != "" || c.Backing != "" || c.Agent != "" || c.Translation != "" || c.Roman != "" || c.Kana != "" {
			if kind != "TTML" {
				kind = lyrics.EchoJSON
			}
		}
		if (kind == "TXT" || kind == "LRC" || kind == "增强 LRC") && c.End > 0 {
			kind = lyrics.EchoJSON
		}
		if len(c.Words) > 0 {
			if kind == "LRC" || kind == "TXT" {
				kind = "增强 LRC"
			}
			if kind == "VTT" || kind == "SRT" {
				kind = lyrics.EchoJSON
			}
		}
	}
	if kind == lyrics.EchoJSON {
		d.confirmFormat(kind, func() { d.saveEcho(saved) })
		return
	}
	text, err := d.book.Render(kind)
	if err != nil {
		d.a.notice(err)
		return
	}
	ext := lyrics.Extension(kind)
	d.confirmFormat(kind, func() {
		d.saveCopy(text, ext, saved)
	})
}

func (d *lyricDesk) sourceDialog(panel ui.Element) {
	panel.Style(s.Width(780), s.MaxWidth(s.Percent(91)), s.Height(675), s.MaxHeight(s.Percent(90)), s.Padding(22), s.Gap(13), s.Radius(14), enter)
	dialogTitle("file-pen-line", "编辑歌词源文", func() { d.sourceOpen.Set(false) })
	var raw string
	if d.revision == 0 {
		if d.file != nil {
			raw = d.file.raw
		} else {
			raw = firstValue(d.e.values(d.book.Key))
		}
	} else {
		text, err := d.book.Render(d.book.Mode)
		if err == nil {
			raw = text
		} else {
			raw, _ = d.book.Render("LRC")
		}
	}
	value := ui.NewSignal(raw)
	if raw != "" {
		ui.Text("载入后重建时间轴，保留未对齐的附加轨。").Style(caption)
	}
	ui.TextArea(value).Placeholder("输入或粘贴歌词…").Style(fieldStyle, grow, s.Height(s.Fill), s.FontSize(15), s.LineHeight(1.65), s.Padding(14)).Label("多行歌词源文").AutoFocus()
	ui.Row().Style(s.NoShrink(true), s.Gap(9)).Children(func() {
		ui.Text(func() string {
			v := value.Get()
			return fmt.Sprintf("%s  ·  %d 行", d.a.formatName(lyrics.Detect(v)), strings.Count(v, "\n")+1)
		}).Style(caption, grow)
		action("", "另存源文…", ghost, func() {
			ext := "txt"
			if d.file != nil && lyrics.Writable(d.file.path) {
				ext = strings.TrimPrefix(filepath.Ext(d.file.path), ".")
			} else if d.file != nil {
				ext = lyrics.Extension(lyrics.Detect(value.Peek()))
			}
			d.saveCopy(value.Peek(), ext, nil)
		})
		action("", "取消", button, func() { d.sourceOpen.Set(false) })
		dialogAction("", "载入时间轴", func() {
			if value.Peek() == raw {
				d.sourceOpen.Set(false)
				return
			}
			next, e := d.book.ReplaceMain(value.Peek())
			if e != nil {
				d.a.notice(e)
				return
			}
			d.replaceSheet(next)
			d.current.Set(0)
			d.word.Set(0)
			d.mark(true, true)
			d.visible(0)
			d.sourceOpen.Set(false)
		}, nil)
	})
}
