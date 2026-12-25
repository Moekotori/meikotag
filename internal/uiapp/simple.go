package uiapp

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

// Only parse the filename, never a library display name. Keep this small
// value around while typing and build a patch only on explicit acceptance.
type filenameHint struct{ title, artist string }

func suggestFilename(path string) filenameHint {
	q := match.FromTrack(media.Record{Summary: media.Summary{Path: path}})
	return filenameHint{strings.TrimSpace(q.Title), strings.TrimSpace(q.Artist)}
}

func (h filenameHint) blanks(e *editor) filenameHint {
	title, artist := e.values("TITLE"), e.values("ARTIST")
	// Some files use "title - artist". A known value can disambiguate
	// the order. Don't offer a duplicate or undo an intentional clear.
	if len(title) == 1 && strings.EqualFold(title[0], h.artist) ||
		len(artist) == 1 && strings.EqualFold(artist[0], h.title) {
		h.title, h.artist = h.artist, h.title
	}
	if _, changed := e.patch.Tags["TITLE"]; changed || len(title) != 0 {
		h.title = ""
	}
	if _, changed := e.patch.Tags["ARTIST"]; changed || len(artist) != 0 {
		h.artist = ""
	}
	return h
}

func (a *App) fillFilename(e *editor, hint filenameHint) {
	if a.current.Peek() != e || a.writing.Peek() || e.stale || e.lyricsOnly || hint == (filenameHint{}) || hint.blanks(e) != hint {
		return
	}
	p := media.Patch{Tags: media.Tags{}}
	if hint.title != "" {
		p.Tags["TITLE"] = []string{hint.title}
	}
	if hint.artist != "" {
		p.Tags["ARTIST"] = []string{hint.artist}
	}
	if err := p.Validate(); err != nil {
		a.notice(err)
		return
	}
	a.apply(e, p)
}

func (a *App) filenameOffer(e *editor) {
	if e.stale || e.lyricsOnly || len(e.record.Tags["TITLE"]) != 0 && len(e.record.Tags["ARTIST"]) != 0 {
		return
	}
	parsed := ui.NewSignal(suggestFilename(e.record.Path))
	hint := ui.NewMemo(func() filenameHint {
		e.fields.Get()
		return parsed.Get().blanks(e)
	})
	filenameCard(parsed, hint.Get, a.shortEditor, func(h filenameHint) { a.fillFilename(e, h) })
}

func (a *App) shortEditor() bool { return a.c.Size().Get().Height < 745 }

// Share the exact same preview and swap controls with the practice song.
// Only the caller decides where the accepted values go.
func filenameCard(parsed *ui.Signal[filenameHint], hint func() filenameHint, compact func() bool, accept func(filenameHint)) {
	ui.Show(func() bool { return hint() != (filenameHint{}) }, func() {
		ui.Row().Style(s.Margin(10, 0, 0, 0), s.Radius(7), s.Padding(12, 13), s.Gap(12), s.NoShrink(true), s.Background(tint),
			s.When(compact, s.Margin(5, 0, 0, 0), s.Padding(5, 10), s.Gap(9))).Children(func() {
			icon("file-text", 19).Style(s.TextColor(blue))
			ui.Column().Style(grow, s.Gap(4), s.When(compact, s.Gap(2))).Children(func() {
				ui.Text("从文件名识别").Style(subhead, s.FontSize(14))
				ui.DynamicOn(hint, func(h filenameHint) {
					line := func(name, value string) {
						if value != "" {
							ui.Row().Style(s.Gap(9)).Children(func() {
								ui.Text(name).Style(caption, s.Width(42))
								ui.Text(value).Style(label, grow, s.FontSize(13)).Tooltip(value)
							})
						}
					}
					line("曲名", h.title)
					line("艺术家", h.artist)
				})
			})
			ui.Show(func() bool {
				h := hint()
				return h.title != "" && h.artist != "" && h.title != h.artist
			}, func() {
				action("arrow-up-down", "互换", ghost, func() {
					h := parsed.Peek()
					parsed.Set(filenameHint{h.artist, h.title})
				}).Style(smallStyle, s.Padding(0, 4), s.NoShrink(true)).Tooltip("互换建议中的曲名和艺术家")
			})
			action("", "一键填入", button, func() { accept(ui.Untrack(hint)) }).Style(s.Height(33), s.TextColor(blue), s.NoShrink(true)).Tooltip("只填入空白项，不会直接写入文件")
		})
	})
}

func (a *App) simpleTools(e *editor) {
	a.filenameOffer(e)
	ui.Box().Style(rule, s.Margin(17, 0, 4, 0), s.When(a.shortEditor, s.Margin(5, 0, 0, 0)))
	row := func(glyph, name string, content func()) {
		ui.Row().Style(s.Height(49), s.NoShrink(true), s.Gap(10), s.When(a.shortEditor, s.Height(37))).Children(func() {
			icon(glyph, 17).Style(s.TextColor(muted))
			ui.Text(name).Style(label, s.Width(60))
			content()
		})
	}
	row("image", "封面", func() {
		ui.Show(func() bool { return e.cover.Get() != nil && e.externalArt() }, func() {
			ui.Text("文件夹中的图片，尚未导入").Style(caption, grow).Tooltip(e.external.Path)
			action("", "用这张封面", ghost, func() { a.embedFolderCover(e) }).Style(s.TextColor(blue))
		}, func() {
			hint := "可直接拖入图片"
			if len(e.art()) != 0 || !e.patch.ChangeCover && e.record.HasCover {
				hint = "已添加"
			}
			ui.Text(hint).Style(caption, grow)
			action("", "选择图片", ghost, func() { a.pickCover(e) }).Style(s.TextColor(blue))
		})
	})
	row("captions", "歌词", func() {
		state, label := "可粘贴或导入歌词", "添加歌词"
		if e.hasLyrics() {
			state, label = "已添加", "编辑歌词"
		} else if e.initialLyricKey() != "LYRICS" {
			state = "缺少歌词原文"
		}
		ui.Text(state).Style(caption, grow)
		action("", label, ghost, func() { a.editSongLyrics(e.record.ID) }).Style(s.TextColor(blue))
	})
	ui.Box().Style(rule, s.Margin(4, 0), s.When(a.shortEditor, s.Margin(1, 0)))
	row("sliders-horizontal", "更多标签", func() {
		hidden := 0
		for key := range e.patch.Tags {
			if key != "TITLE" && key != "ARTIST" && key != "ALBUM" && !media.IsLyrics(key) {
				hidden++
			}
		}
		hint := "音轨号、发行日期、流派等"
		if hidden > 0 {
			hint = "还有 " + count(hidden) + " 项修改"
		}
		ui.Text(hint).Style(caption, grow, s.When(hidden > 0, s.TextColor(amber)))
		action("", "切换到进阶", ghost, func() { a.mode.Set(advancedMode) }).Style(s.TextColor(blue))
	})
}
