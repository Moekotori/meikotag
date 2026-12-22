package uiapp

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

type organizer struct {
	mode          string
	ids           []int64
	text          string
	playlistDir   string
	empty         bool
	exportTargets trackSet
}

func (a *App) organizeDisabled() bool {
	return a.querying.Peek() || a.writing.Peek() || a.scanning.Peek() || a.active.Peek() == 0 || a.multi.Peek() && ui.Untrack(a.numChecked) == 0
}

func (a *App) organizeMenu(m *ui.Menu) {
	off := a.organizeDisabled()
	m.Item(actionsMode+"…").Subtitle("按条件复制、替换、清除字段或修复乱码").Shortcut(ui.Cmd, ui.KeyH).Disabled(off).OnClick(func() { a.openSheet(actionsMode) })
	m.Item(artworkMode + "…").Subtitle("选择同一张图片，或批量调整已有封面").Disabled(off).OnClick(func() { a.openSheet(artworkMode) })
	m.Separator()
	for _, name := range []string{pasteMode, albumMode, folderMode, numberMode, extractMode, renameMode, exportMode} {
		if name == numberMode || name == exportMode {
			m.Separator()
		}
		item := m.Item(name + "…").Disabled(off).OnClick(func() { a.organize(name) })
		if name == pasteMode {
			item.Shortcut(ui.Cmd, ui.KeyI)
		}
		if name == albumMode {
			item.Shortcut(ui.Cmd|ui.Shift, ui.KeyM)
		}
	}
	m.Separator()
	m.Item("撤销草稿修改").Disabled(len(a.past) == 0 || a.writing.Peek()).Shortcut(ui.Cmd, ui.KeyZ).OnClick(func() { a.draftHistory(false) })
	m.Item("重做草稿修改").Disabled(len(a.future) == 0 || a.writing.Peek()).Shortcut(ui.Cmd, ui.KeyY).OnClick(func() { a.draftHistory(true) })
}
func (a *App) organize(mode string) {
	if !a.canWrite() || a.querying.Peek() {
		return
	}
	selection := a.selectionSnapshot(true)
	if selection.n == 0 {
		a.c.Toast("请先选择要整理的歌曲")
		return
	}
	if mode == exportMode {
		a.organizer.Set(&organizer{mode: mode, exportTargets: selection})
		return
	}
	maxRows := 10000
	if mode == pasteMode || mode == albumMode {
		maxRows = 2000
	}
	if selection.n > maxRows {
		a.c.Toast("请选择不超过 " + count(maxRows) + " 首歌曲进行预览")
		return
	}
	ids := slices.AppendSeq(make([]int64, 0, selection.n), selection.ids)
	a.organizer.Set(&organizer{mode: mode, ids: ids})
}

func (a *App) organizeDialog(w *organizer, panel ui.Element) {
	panel.Style(s.Width(670), s.MaxWidth(s.Percent(93)), s.MaxHeight(s.Percent(91)), s.Gap(16), s.Padding(23), s.Radius(13), enter)
	close := func() { a.organizer.Set(nil) }
	dialogTitle("album", w.mode, close)
	ui.Text(fmt.Sprintf("按列表顺序处理 %d 首歌曲", max(len(w.ids), w.exportTargets.n))).Style(subhead)
	empty := ui.NewSignal(w.mode == folderMode || w.empty)
	c := &a.choices
	switch w.mode {
	case albumMode:
		empty = choice(a, &c.AlbumEmpty)
	case folderMode:
		empty = choice(a, &c.FolderEmpty)
	case pasteMode:
		empty = choice(a, &c.PasteEmpty)
	case extractMode:
		empty = choice(a, &c.ExtractEmpty)
	}
	if w.mode == albumMode {
		a.albumSearch(w, panel, empty)
		return
	}
	if w.mode == exportMode {
		words, art := choice(a, &c.ExportWords), choice(a, &c.ExportArt)
		format := ui.NewSignal(c.ExportFormat)
		if a.hideEcho.Peek() && neutralFormat(c.ExportFormat) != c.ExportFormat {
			format.Set("原文")
		}
		remember(a, format, &c.ExportFormat)
		ui.Text("使用音频中已保存的内容。重名自动追加序号，保留已有文件。").Style(label, s.MaxLines(2))
		ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Checkbox(words, "歌词")
			ui.Button("").Label("歌词导出格式").Style(button, s.Gap(8)).Disabled(func() bool { return !words.Get() }).Children(func() {
				ui.Text(func() string {
					if kind := format.Get(); kind != "原文" {
						return kind
					}
					return "原始分轨"
				}).Style(s.NoWrap(true))
				icon("chevron-down", 14)
			}).Menu(func(m *ui.Menu) {
				m.Item("原始分轨").Subtitle("保留所有歌词轨道").OnClick(func() { format.Set("原文") })
				m.Separator()
				a.lyricFormatMenu(m, func(kind string) { format.Set(kind) })
			})
			ui.Checkbox(art, "主封面")
		})
		ui.Text(func() string {
			if !words.Get() {
				return "只导出主封面，不转换图片。"
			}
			if format.Get() == "原文" {
				return "每个歌词轨道单独保存，保留原有时间和标记。"
			}
			return "每首歌转换为一份 " + format.Get() + "。仅保留该格式支持的时间与附加轨，失败原因会列在处理报告中。"
		}).Style(caption, s.MaxLines(2))
		ui.Row().Style(s.Gap(9)).Children(func() {
			ui.Spacer()
			action("", "取消", button, close)
			action("download", "选择目录并导出", primary, func() {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择导出文件夹", Directory: true, DefaultPath: c.ExportDir})
				if err != nil {
					a.notice(err)
					return
				}
				if len(dirs) == 0 || !a.canWrite() {
					return
				}
				c.ExportDir = dirs[0]
				a.savePrefsSoon()
				close()
				kind := format.Peek()
				if !words.Peek() {
					kind = ""
				}
				a.runJob(job{batchPanel: batchPanel{targets: w.exportTargets}, output: dirs[0], exportFormat: kind, exportArt: art.Peek()})
			}).Disabled(func() bool { return !art.Get() && !words.Get() })
		})
		return
	}
	text := ui.NewSignal(w.text)
	playlistDir := ui.NewSignal(w.playlistDir)
	firstTrack, disc := ui.NewSignal(c.Start), ui.NewSignal(c.Disc)
	autoDisc, totals := ui.NewSignal(c.ByDisc), ui.NewSignal(c.Totals)
	switch w.mode {
	case pasteMode:
		ui.Text("粘贴官网曲目、Markdown 表格或多行署名。支持 DISC、Vocal、作曲、原曲和編曲等字段。").Style(caption, s.MaxLines(2))
		ui.TextArea(text).Label("曲目表原文").Placeholder("DISC 1\n01. Artist - Title 03:45\n02. Another song\nVocal：歌手\nArrange：编曲者").Style(fieldStyle, s.Height(285), s.LineHeight(1.45)).AutoFocus()
	case folderMode:
		ui.Text("按 cover、folder、front、album 查找同目录图片。CD1、Disc 2 等目录还会查找上一级。仅预览不会改动音频。").Style(label, s.MaxLines(3), s.LineHeight(1.6))
	case extractMode, renameMode:
		pattern := "{音轨号:02} - {艺术家} - {曲名}"
		last := &c.ExtractPattern
		if w.mode == renameMode {
			pattern = "{艺术家} - {曲名}"
			last = &c.RenamePattern
			playlistDir.Set(first(w.playlistDir, c.PlaylistDir))
			remember(a, playlistDir, &c.PlaylistDir)
		}
		text.Set(first(w.text, first(*last, pattern)))
		rememberValid(a, text, last, func(pattern string) bool { return len(pattern) <= 4096 })
		ui.TextInput(text).Label("文件名模板").Style(fieldStyle).AutoFocus()
		ui.Text("可用 {曲名}、{艺术家}、{专辑}、{音轨号:02}、{碟号}、{年份} 等，省略扩展名。").Style(caption, s.MaxLines(2))
		ui.Row().Style(s.Gap(6)).Children(func() {
			for _, t := range []string{"{艺术家} - {曲名}", "{音轨号:02}. {曲名}", "{碟号}-{音轨号:02} {曲名}"} {
				action("", t, ghost, func() { text.Set(t) }).Style(smallStyle, s.Background(soft))
			}
		})
		if w.mode == renameMode {
			ui.Text("同名外置歌词会一起改名。自动检查歌曲目录、上一级及常用歌单文件夹中的播放列表。").Style(label, s.MaxLines(2), s.LineHeight(1.45))
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				action("folder-plus", "额外歌单目录", button, func() {
					dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择额外的播放列表目录（包含子目录）", Directory: true})
					if err != nil {
						a.notice(err)
						return
					}
					if len(dirs) > 0 {
						playlistDir.Set(dirs[0])
					}
				}).Style(smallStyle)
				ui.Text(func() string { return first(playlistDir.Get(), "可选，包含子目录") }).Style(caption, grow).Tooltip(playlistDir.Get)
				ui.Show(func() bool { return playlistDir.Get() != "" }, func() {
					tool("x", "移除额外歌单目录", func() { playlistDir.Set("") })
				})
			})
			ui.Text("跳过重名、已有草稿和外部曲库关联文件。预览后确认才会改名。").Style(caption, s.TextColor(amber), s.MaxLines(2))
		}
	case numberMode:
		remember(a, autoDisc, &c.ByDisc)
		remember(a, totals, &c.Totals)
		rememberNumber := func(s *ui.Signal[string], dest *string, minValue int) {
			rememberValid(a, s, dest, func(value string) bool {
				n, err := strconv.Atoi(strings.TrimSpace(value))
				return err == nil && n >= minValue && n <= 9999 && len(value) <= 16
			})
		}
		rememberNumber(firstTrack, &c.Start, 0)
		rememberNumber(disc, &c.Disc, 1)
		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Text("起始音轨").Style(label)
			ui.TextInput(firstTrack).Label("起始音轨").Style(fieldStyle, grow)
			ui.Text("默认碟号").Style(label)
			ui.TextInput(disc).Label("默认碟号").Style(fieldStyle, grow)
		})
		ui.Checkbox(autoDisc, "按 CD / Disc 文件夹或现有碟号分别编号")
		ui.Checkbox(totals, "用所选曲目统计每碟总音轨数和整专总碟数")
	}
	if w.mode != renameMode && w.mode != numberMode {
		ui.Checkbox(empty, "只填入空字段")
	}
	ui.Row().Style(s.Gap(9)).Children(func() {
		ui.Spacer()
		action("", "取消", button, close)
		action("table-2", "识别并预览", primary, func() {
			o := planOptions{ids: w.ids, mode: w.mode, empty: empty.Peek(), text: text.Peek(), playlistDir: playlistDir.Peek(), byDisc: autoDisc.Peek(), totals: totals.Peek()}
			var err error
			switch w.mode {
			case extractMode, renameMode:
				o.pattern, err = organize.Compile(o.text, w.mode == extractMode)
			case numberMode:
				o.start, err = strconv.Atoi(strings.TrimSpace(firstTrack.Peek()))
				if err == nil {
					o.disc, err = strconv.Atoi(strings.TrimSpace(disc.Peek()))
				}
				if err != nil || o.start < 0 || o.start > 9999 || o.disc < 1 || o.disc > 999 {
					a.c.Toast("请输入 0–9999 的音轨号和 1–999 的碟号")
					return
				}
			}
			if err != nil {
				a.notice(err)
				return
			}
			close()
			a.preparePlan(o)
		})
	})
}

func (a *App) albumTerm(ids []int64) string {
	e := a.current.Peek()
	if e == nil || !slices.Contains(ids, e.record.ID) {
		return ""
	}
	dir := filepath.Dir(e.record.Path)
	if organize.FolderDisc(e.record.Path) != "" {
		dir = filepath.Dir(dir)
	}
	return first(e.track().Album, filepath.Base(dir))
}
