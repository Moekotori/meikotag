package uiapp

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

// Prefer the main lane, otherwise use the first remaining key in the
// merged view without copying all tag values or sorting a list of lanes.
func (e *editor) initialLyricKey() string {
	return e.lyricLane(false)
}

func (e *editor) lyricLane(originalOnly bool) string {
	if len(e.values("LYRICS")) > 0 {
		return "LYRICS"
	}
	accept := media.IsLyrics
	if originalOnly {
		accept = media.IsOriginal
	}
	var first string
	for _, tags := range [...]media.Tags{e.record.Tags, e.patch.Tags} {
		for k := range tags {
			if (first == "" || k < first) && accept(k) && len(e.values(k)) != 0 {
				first = k
			}
		}
	}
	if first == "" {
		return "LYRICS"
	}
	return first
}

// Both the list's plus button and the inspector can open a song whose
// only text is a translation. Start the original on its own lane.
func (a *App) editSongLyrics(id int64) {
	a.active.Set(id)
	if e := a.current.Peek(); e != nil && e.record.ID == id {
		if !e.hasLyrics() {
			e.lyricKey.Set("LYRICS")
		} else if len(e.values(e.lyricKey.Peek())) == 0 {
			e.lyricKey.Set(e.lyricLane(true))
		}
	}
	a.tab.Set("lyrics")
}

// Defer directory I/O until a lyrics surface needs it. All three surfaces
// share one result per editor and selecting a different track cancels it.
func (a *App) findSidecars(e *editor) {
	if e == nil || e.sidecarCtx == nil {
		return
	}
	ctx := e.sidecarCtx
	e.sidecarCtx = nil
	go func() {
		files := lyrics.FindSidecars(ctx, e.record.Path)
		if len(files) != 0 && ctx.Err() == nil {
			a.c.Post(func() {
				if ctx.Err() == nil && a.current.Peek() == e {
					e.sidecars.Set(files)
				}
			})
		}
	}()
}

func sidecarMenu(m *ui.Menu, files []string, load func([]string)) {
	if len(files) > 1 {
		m.Item("按原文、翻译与罗马音载入").OnClick(func() { load(files) })
		m.Separator()
	}
	for _, path := range files {
		m.Item(filepath.Base(path)).OnClick(func() { load([]string{path}) })
	}
}

// Both editors offer the same files and grouping. Let each editor keep
// its own confirmation, staging and undo behavior.
func sidecarNotice(e *editor, load func([]string)) {
	ui.Dynamic(func() {
		files := e.sidecars.Get()
		if len(files) == 0 {
			return
		}
		ui.Row().Style(s.NoShrink(true), s.Padding(6, 9), s.Gap(8), s.Radius(8), s.Background(soft)).Children(func() {
			icon("file-text", 15).Style(s.TextColor(blue))
			ui.Text(fmt.Sprintf("发现 %d 份同名歌词", len(files))).Style(label, grow)
			action("", "载入", ghost, nil).Style(smallStyle, s.TextColor(blue), s.Height(26)).Menu(func(m *ui.Menu) {
				sidecarMenu(m, files, load)
			})
		})
	})
}

func (a *App) importLyrics(e *editor, path, charset string) {
	if path == "" {
		return
	}
	key := e.lyricKey.Peek()
	if key == "LYRICS" {
		key = lyrics.Companion(path)
	}
	go func() {
		doc, err := lyrics.Open(path, charset)
		a.c.Post(func() {
			if a.current.Peek() != e {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			if strings.TrimSpace(doc.Text) == "" {
				a.c.Toast("歌词文件为空")
				return
			}
			a.chooseLyricEncoding(doc, func(doc lyrics.Document) {
				if a.current.Peek() != e || a.writing.Peek() {
					return
				}
				fill := func() {
					if a.current.Peek() != e || a.writing.Peek() {
						return
					}
					a.apply(e, media.Patch{Tags: media.Tags{key: media.KeepOtherLyrics(e.values(key), doc.Text)}})
					e.lyricKey.Set(key)
					a.tab.Set("lyrics")
					a.c.Toast(doc.Encoding + " 歌词已加入草稿")
				}
				if len(e.values(key)) > 0 {
					a.ask("替换"+fieldName(key)+"？", filepath.Base(path)+" 将载入当前草稿。", "载入", fill)
				} else {
					fill()
				}
			})
		})
	}()
}
func (a *App) exportLyrics(e *editor, text, kind string) {
	key := e.lyricKey.Peek()
	tags := e.allTags()
	if kind != "原文" {
		input := tags
		if key != lyrics.Main && kind != lyrics.EchoJSON {
			input = media.Tags{lyrics.Main: {text}}
		}
		if book, err := lyrics.OpenSheet(input, e.record.Millis, lyrics.Main); err == nil {
			if loss := book.Losses(kind); len(loss) > 0 {
				a.ask("以 "+kind+" 导出？", "此副本可能缺少"+strings.Join(loss, "、")+"。选择原文可保留源文件格式。", "继续导出", func() {
					if a.current.Peek() == e {
						a.writeTrack(e, text, kind, key, tags)
					}
				})
				return
			}
		}
	}
	a.writeTrack(e, text, kind, key, tags)
}
func (a *App) writeTrack(e *editor, text, kind, key string, tags media.Tags) {
	out, err := lyrics.ExportTrack(tags, e.record.Millis, key, kind)
	if kind == lyrics.EchoJSON && errors.Is(err, lyrics.ErrEchoLimit) {
		if book, err := lyrics.OpenSheet(tags, e.record.Millis, lyrics.Main); err == nil && len(book.Notes) == 0 {
			a.saveEchoParts(e.record.Path, book, false, nil)
			return
		}
	}
	if err != nil {
		a.notice(err)
		return
	}
	format := kind
	if kind == "原文" {
		format = lyrics.Detect(text)
	}
	if kind == lyrics.EchoJSON {
		key = lyrics.Main
	}
	suffix := lyrics.Suffix(key, format)
	stem := strings.TrimSuffix(e.record.Path, filepath.Ext(e.record.Path))
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出歌词", DefaultPath: stem + suffix, Filters: []mygo.FileFilter{{Name: kind, Extensions: []string{strings.TrimPrefix(filepath.Ext(suffix), ".")}}, {Name: "歌词文件", Extensions: lyrics.TextExtensions()}}})
	if err != nil || path == "" {
		a.notice(err)
		return
	}
	if err = lyrics.Export(path, out); err != nil {
		a.notice(err)
		return
	}
	a.c.Toast("已导出 " + filepath.Base(path))
}
func lyricName(k string) string {
	switch k {
	case "LYRICS":
		return "原文"
	case "LYRICS:ROMANIZATION":
		return "罗马音"
	case "LYRICS:TRANSLATION":
		return "翻译"
	case "LYRICS:WORD":
		return "逐字"
	case "LYRICS:KANA":
		return "假名"
	case "LYRICS:ECHO":
		return "多轨原稿"
	case "LYRICS:SOURCE":
		return "合并前原文"
	}
	if k == "SYLT:und:" {
		return "同步歌词 · SYLT"
	}
	if strings.HasPrefix(k, "SYLT:") {
		return "同步歌词 · " + strings.TrimPrefix(k, "SYLT:")
	}
	return strings.TrimPrefix(k, "LYRICS:")
}
func (a *App) lyricEditor(e *editor) {
	ui.Column().Style(grow, s.Padding(15, 20, 13, 20), s.Gap(12)).Children(func() {
		keys := []string{"LYRICS", "LYRICS:TRANSLATION", "LYRICS:ROMANIZATION", "LYRICS:WORD", "LYRICS:KANA"}
		if e.record.SupportsSYLT() {
			keys = append(keys, "SYLT:und:")
		}
		for _, k := range e.allTags().LyricsKeys() {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
		ui.Row().Style(s.Gap(7), s.NoShrink(true)).Children(func() {
			ui.SelectNamed(e.lyricKey, keys, func(k string) string {
				n := lyricName(k)
				if len(e.values(k)) > 1 {
					n += fmt.Sprintf("  ·  %d 份，编辑第 1 份", len(e.values(k)))
				} else if len(e.values(k)) > 0 {
					n += "  ·  有内容"
				}
				return n
			}).Label("歌词轨道").Style(grow, s.Height(34), s.FontSize(13))
			action("upload", "导入", button, func() {
				a.importLyrics(e, a.chooseFile("选择歌词文件", lyrics.Extensions), "")
			}).Style(smallStyle, s.Height(33))
			tool("download", "导出歌词", nil).Menu(func(m *ui.Menu) {
				export := func(kind string) { a.exportLyrics(e, firstValue(e.values(e.lyricKey.Peek())), kind) }
				m.Item("原文").OnClick(func() { export("原文") })
				a.lyricFormatMenu(m, export)
			})
			tool("ellipsis", "歌词选项", nil).Menu(func(m *ui.Menu) {
				current := firstValue(e.values(e.lyricKey.Peek()))
				m.Item("精确偏移…").Subtitle("按毫秒调整当前轨道或全部轨道").OnClick(func() { a.timeEdit.Set(e) })
				if !a.hideEcho.Peek() {
					m.Item("合并为 ECHO 歌词…").Subtitle("原文、翻译、罗马音、假名与逐字信息").OnClick(func() {
						document, err := lyrics.ExportEcho(e.allTags(), e.record.Millis)
						if err != nil {
							a.notice(err)
							return
						}
						old := firstValue(e.values("LYRICS"))
						if document == old {
							a.c.Toast("原文已经是当前的 ECHO 文档")
							return
						}
						a.ask("将多轨合并到原文？", "合并后原文会变为多轨 JSON，附加轨仍保留。部分播放器可能直接显示 JSON。", "合并到草稿", func() {
							tags := media.Tags{"LYRICS": {document}}
							if old != "" && lyrics.Detect(old) != lyrics.EchoJSON && len(e.values("LYRICS:SOURCE")) == 0 {
								tags["LYRICS:SOURCE"] = []string{old}
							}
							a.applyLyricTracks(e, tags)
							e.lyricKey.Set("LYRICS")
						})
					})
					if lyrics.Detect(current) == lyrics.EchoJSON {
						m.Item("将 ECHO 文档拆成多轨").OnClick(func() {
							tags, err := lyrics.EchoTracks(current)
							if err != nil {
								a.notice(err)
								return
							}
							a.ask("拆分 ECHO 歌词？", "生成原文、译文和相应附加轨。完整文档会保留在 ECHO 原稿轨中。", "拆分", func() {
								tags["LYRICS:ECHO"] = []string{current}
								a.applyLyricTracks(e, tags)
								e.lyricKey.Set("LYRICS")
							})
						})
					}
				}
				m.Submenu("按编码导入", func(sub *ui.Menu) {
					encodingMenu(sub, func(enc string) { a.importLyrics(e, a.chooseFile("导入 "+enc+" 歌词", lyrics.Extensions), enc) })
				})
				m.Item("清空此轨").OnClick(func() {
					key := e.lyricKey.Peek()
					clearTrack := func() { a.apply(e, media.Patch{Tags: media.Tags{key: nil}}) }
					if n := len(e.values(key)); n > 1 {
						a.ask(fmt.Sprintf("清空此轨的 %d 份歌词？", n), "其他轨道将保留。只想修改第一份时，请直接编辑文本。", "全部清空", clearTrack)
					} else {
						clearTrack()
					}
				})
				m.Item("还原此轨").OnClick(func() { k := e.lyricKey.Peek(); a.apply(e, media.Patch{Tags: media.Tags{k: e.record.Tags[k]}}) })
			})
		})
		sidecarNotice(e, func(files []string) {
			if len(files) == 1 {
				a.importLyrics(e, files[0], "")
			} else {
				a.importCompanions(e, files)
			}
		})
		ui.DynamicOn(e.lyricKey.Get, func(key string) {
			// Keep the original tail across a clear followed by more typing.
			initial := e.values(key)
			value := ui.NewSignal(firstValue(initial))
			update := func(text string) { a.set(e, key, media.KeepOtherLyrics(initial, text)) }

			var area *ui.TextAreaElement
			replace := func(text string) {
				if area == nil || !area.Valid() {
					return
				}
				area.ReplaceText(0, utf8.RuneCountInString(value.Peek()), text)
				update(text)
			}
			shift := func(ms int64) {
				text, err := lyrics.Shift(value.Peek(), ms)
				if err != nil {
					a.notice(err)
					return
				}
				replace(text)
			}
			setTime := func() {
				if area == nil || !area.Valid() {
					return
				}
				_, pos := area.TextSelection()
				r := []rune(value.Peek())
				pos = min(len(r), max(0, pos))
				for pos > 0 && r[pos-1] != '\n' {
					pos--
				}
				end := pos
				for end < len(r) && r[end] != '\n' {
					end++
				}
				line := string(r[pos:end])
				n := 0
				if loc := lyrics.LRCStamp.FindStringIndex(line); loc != nil && loc[0] == 0 {
					n = utf8.RuneCountInString(line[:loc[1]])
				}
				prefix := "[" + lyrics.Time(a.player.position()) + "]"
				area.ReplaceText(pos, pos+n, prefix)
				update(value.Peek())
				to := min(utf8.RuneCountInString(value.Peek()), end+len(prefix)-n+1)
				area.SetTextSelection(to, to)
				area.Focus()
			}
			canStamp := func() bool {
				switch lyrics.Detect(value.Get()) {
				case "纯文本", "空白", "LRC", "增强 LRC":
					return true
				}
				return false
			}
			ui.Shortcut(ui.Cmd, ui.KeyT, func() {
				if !a.c.ShortcutRepeated() && ui.Untrack(canStamp) {
					setTime()
				}
			})
			ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				action("clock-3", "打轴", gentle, setTime).Style(smallStyle).Tooltip("纯文本和 LRC 可标记当前试听时间 · Ctrl+T").Disabled(func() bool { return !canStamp() })
				action("", "−100 ms", ghost, func() { shift(-100) }).Style(smallStyle)
				action("", "+100 ms", ghost, func() { shift(100) }).Style(smallStyle)
				action("", "偏移…", ghost, func() { a.timeEdit.Set(e) }).Style(smallStyle).Tooltip("设置毫秒数或同时调整多轨")
				ui.Spacer()
				action("", "同步预览", ghost, func() { a.tab.Set("preview") }).Style(smallStyle, s.TextColor(blue))
			})
			area = ui.TextArea(value).OnChange(func() { update(value.Peek()) }).
				Placeholder("在这里输入、粘贴或拖入歌词文件…")
			area.Label("歌词文本").Style(grow, s.Background(mist), s.BorderWidth(1), s.BorderColor(line), s.Padding(14), s.FontSize(14), s.LineHeight(1.75), s.Radius(10), s.Focused(s.BorderColor(blue)))
			ui.Row().Style(s.NoShrink(true), s.Gap(7)).Children(func() {
				ui.Text(func() string {
					return a.formatName(lyrics.Detect(value.Get())) + "  ·  " + strconv.Itoa(strings.Count(value.Get(), "\n")+1) + " 行"
				}).Style(caption)
				ui.Spacer()
				action("captions", "详细编辑", gentle, func() { a.openDesk(e) }).Style(smallStyle).Tooltip("逐行与逐字打轴  ·  Ctrl+L")
				tool("replace", "转换当前歌词", nil).Menu(func(m *ui.Menu) {
					convert := func(format string) {
						out, err := lyrics.Convert(value.Peek(), format)
						if err != nil {
							a.notice(err)
							return
						}
						a.ask("转换为 "+format+"？", "转换会按行重建时间轴，逐字与排版信息可能丢失。可用原文导出保留一份。", "转换", func() { replace(out) })
					}
					a.lyricFormatMenu(m, convert)
				})
			})
		})
	})
}
func (a *App) applyLyricTracks(e *editor, tracks media.Tags) {
	patch := make(media.Tags, len(tracks))
	for k, v := range tracks {
		if len(v) == 1 && media.IsLyrics(k) {
			v = media.KeepOtherLyrics(e.values(k), v[0])
		}
		patch[k] = v
	}
	a.apply(e, media.Patch{Tags: patch})
}
