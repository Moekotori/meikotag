package uiapp

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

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
			fill := func() {
				a.apply(e, media.Patch{Tags: media.Tags{key: media.KeepOtherLyrics(e.values(key), doc.Text)}})
				e.lyricKey.Set(key)
				a.tab.Set("lyrics")
				a.c.Toast("已导入 " + doc.Encoding + " 歌词，保存后内嵌到文件")
			}
			if len(e.values(key)) > 0 {
				a.ask("替换"+fieldName(key)+"？", filepath.Base(path)+" 将载入当前草稿，保存后写入音频。", "载入", fill)
			} else {
				fill()
			}
		})
	}()
}
func (a *App) exportLyrics(e *editor, text, kind string) {
	if kind == "原文" {
		a.writeLyrics(e, text, kind)
		return
	}
	tags := media.Tags{lyrics.Main: {text}}
	if kind == lyrics.EchoJSON {
		tags = e.allTags()
	}
	book, err := lyrics.OpenSheet(tags, e.record.Millis, lyrics.Main)
	if err != nil {
		a.notice(err)
		return
	}
	convert := func() {
		if a.current.Peek() != e {
			return
		}
		var out string
		var err error
		if kind == lyrics.EchoJSON {
			out, err = lyrics.ExportEcho(tags, e.record.Millis)
			if errors.Is(err, lyrics.ErrEchoLimit) && len(book.Notes) == 0 {
				a.saveEchoParts(e.record.Path, book, false, nil)
				return
			}
		} else {
			out, err = book.Render(kind)
		}
		if err != nil {
			a.notice(err)
			return
		}
		a.writeLyrics(e, out, kind)
	}
	if loss := book.Losses(kind); len(loss) > 0 {
		a.ask("以 "+kind+" 导出？", "此副本可能缺少"+strings.Join(loss, "、")+"。选择原文可保留源文件格式。", "继续导出", convert)
	} else {
		convert()
	}
}
func (a *App) writeLyrics(e *editor, out, kind string) {
	text := out
	ext := strings.ToLower(kind)
	if kind == lyrics.EchoJSON {
		ext = "echo-lyrics.json"
	}
	if kind == "原文" {
		ext = strings.ToLower(lyrics.Detect(text))
		if ext == "增强 lrc" {
			ext = "lrc"
		}
		if !lyrics.Supported("x." + ext) {
			ext = "txt"
		}
		if lyrics.Detect(text) == lyrics.EchoJSON {
			ext = "echo-lyrics.json"
		}
		switch lyrics.Detect(text) {
		case "Lyrics JSON":
			ext = "lyrics.json"
		case "Lyrics YAML":
			ext = "lyricsfile.yml"
		}
	}
	stem := strings.TrimSuffix(e.record.Path, filepath.Ext(e.record.Path))
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出歌词", DefaultPath: stem + "." + ext, Filters: []mygo.FileFilter{{Name: kind, Extensions: []string{ext}}, {Name: "歌词文件", Extensions: lyrics.Extensions}}})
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
		return "ECHO 原稿"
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
				for _, format := range []string{"原文", lyrics.EchoJSON, "LRC", "TXT", "SRT", "VTT", "TTML"} {
					m.Item(format).OnClick(func() { a.exportLyrics(e, firstValue(e.values(e.lyricKey.Peek())), format) })
				}
			})
			tool("ellipsis", "歌词选项", nil).Menu(func(m *ui.Menu) {
				current := firstValue(e.values(e.lyricKey.Peek()))
				m.Item("精确偏移…").Subtitle("按毫秒调整当前轨道或全部轨道").OnClick(func() { a.timeEdit.Set(e) })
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
					a.ask("将多轨合并到原文？", "ECHO 可从内嵌的 JSON 文档读取多轨。其他播放器可能直接显示 JSON。保留附加轨，保存后生效。", "合并到草稿", func() {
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
				m.Submenu("按编码导入", func(sub *ui.Menu) {
					for _, enc := range []string{"UTF-8", "UTF-16 LE", "UTF-16 BE", "GB18030", "Big5", "Shift JIS"} {
						sub.Item(enc).OnClick(func() { a.importLyrics(e, a.chooseFile("导入 "+enc+" 歌词", lyrics.Extensions), enc) })
					}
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
		ui.Dynamic(func() {
			files := e.sidecars.Get()
			if len(files) == 0 {
				return
			}
			ui.Row().Style(s.NoShrink(true), s.Padding(6, 9), s.Gap(8), s.Radius(8), s.Background(soft)).Children(func() {
				icon("file-text", 15).Style(s.TextColor(blue))
				ui.Text(fmt.Sprintf("发现 %d 份同名歌词", len(files))).Style(label, grow)
				action("", "载入", ghost, nil).Style(smallStyle, s.TextColor(blue), s.Height(26)).Menu(func(m *ui.Menu) {
					if len(files) > 1 {
						m.Item("按原文、翻译与罗马音载入").OnClick(func() { a.importCompanions(e, files) })
						m.Separator()
					}
					for _, path := range files {
						m.Item(filepath.Base(path)).OnClick(func() { a.importLyrics(e, path, "") })
					}
				})
			})
		})
		ui.DynamicOn(e.lyricKey.Get, func(key string) {
			// Keep the original tail across a clear followed by more typing.
			initial := e.values(key)
			value := ui.NewSignal(firstValue(initial))
			update := func(text string) { a.set(e, key, media.KeepOtherLyrics(initial, text)) }
			preview := ui.NewSignal(false)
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
					return !preview.Get()
				}
				return false
			}
			ui.Shortcut(ui.Cmd, ui.KeyT, func() {
				if canStamp() {
					setTime()
				}
			})
			ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				action("clock-3", "打轴", gentle, setTime).Style(smallStyle).Tooltip("纯文本和 LRC 可标记当前试听时间 · Ctrl+T").Disabled(func() bool { return !canStamp() })
				action("", "−100 ms", ghost, func() { shift(-100) }).Style(smallStyle).Disabled(preview)
				action("", "+100 ms", ghost, func() { shift(100) }).Style(smallStyle).Disabled(preview)
				action("", "偏移…", ghost, func() { a.timeEdit.Set(e) }).Style(smallStyle).Tooltip("设置毫秒数或同时调整多轨")
				ui.Spacer()
				ui.Button(func() string {
					if preview.Get() {
						return "返回编辑"
					}
					return "同步预览"
				}).OnClick(func() { preview.Set(!preview.Peek()) }).Style(ghost, smallStyle, s.TextColor(blue))
			})
			ui.Show(preview, func() { a.previewLyrics(value.Peek()) }, func() {
				area = ui.TextArea(value).OnChange(func() { update(value.Peek()) }).
					Placeholder("在这里输入、粘贴或拖入歌词文件…")
				area.Label("内嵌歌词").Style(grow, s.Background(mist), s.BorderWidth(1), s.BorderColor(line), s.Padding(14), s.FontSize(14), s.LineHeight(1.75), s.Radius(10), s.Focused(s.BorderColor(blue)))
			})
			ui.Row().Style(s.NoShrink(true), s.Gap(7)).Children(func() {
				ui.Text(func() string {
					return lyrics.Detect(value.Get()) + "  ·  " + strconv.Itoa(strings.Count(value.Get(), "\n")+1) + " 行"
				}).Style(caption)
				ui.Spacer()
				action("captions", "详细编辑", gentle, func() { a.openDesk(e) }).Style(smallStyle).Tooltip("逐行与逐字打轴  ·  Ctrl+L")
				tool("replace", "转换当前歌词", nil).Disabled(preview).Menu(func(m *ui.Menu) {
					for _, format := range []string{"LRC", "TXT", "SRT", "VTT", "TTML"} {
						m.Item("转成 " + format).OnClick(func() {
							out, err := lyrics.Convert(value.Peek(), format)
							if err != nil {
								a.notice(err)
								return
							}
							a.ask("转换为 "+format+"？", "转换会按行重建时间轴，逐字与排版信息可能丢失。可用原文导出保留一份。", "转换", func() { replace(out) })
						})
					}
				})
			})
		})
	})
}
func (a *App) previewLyrics(raw string) {
	lines := lyrics.Parse(raw)
	type item struct {
		i    int
		line lyrics.Line
	}
	items := make([]item, len(lines))
	var timed []item
	for i, v := range lines {
		items[i] = item{i, v}
		if v.Start >= 0 {
			timed = append(timed, items[i])
		}
	}
	slices.SortStableFunc(timed, func(a, b item) int { return cmp.Compare(a.line.Start, b.line.Start) })
	playing := ui.NewSignal(-1)
	list := ui.List(items, func(t item) int { return t.i }, func(t item, _ ui.ListRow) {
		ui.Row().Style(s.Padding(10), s.Gap(10), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(hover)), s.When(func() bool { return playing.Get() == t.i }, s.Background(tint), s.TextColor(blue)), wash).OnClick(func() {
			if t.line.Start >= 0 {
				a.player.seek(t.line.Start)
			}
		}).Children(func() {
			if t.line.Start >= 0 {
				ui.Text(lyrics.Time(t.line.Start)).Style(caption, figures, s.NoShrink(true))
			}
			ui.Text(t.line.Text).Style(grow, s.LineHeight(1.45))
		})
	})
	list.Style(grow)
	list.Children(func() { ui.Text("没有可预览的歌词行").Style(label) })
	ui.Watch(a.player.ms.Get, func(ms, _ int64) {
		at := sort.Search(len(timed), func(i int) bool { return timed[i].line.Start > ms })
		target := -1
		if at > 0 {
			target = timed[at-1].i
		}
		if playing.Peek() == target {
			return
		}
		playing.Set(target)
		if target >= 0 {
			revealCue(list, target)
		}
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
