package uiapp

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

type organizer struct {
	disc          *discReview
	sourceLyrics  *sourceLyrics
	board         *releaseBoard
	archive       *archiveDisplay
	split         *organize.SplitOptions
	gain          *gainRequest
	tone          *toneRequest
	acoustic      *fingerprintState
	art           *artPicker
	grid          *cellGrid
	spill         bool
	collection    *collectionView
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
	a.collectionMenu(m)
	m.Separator()
	off := a.organizeDisabled()
	a.quickTagMenu(m, off)
	m.Item(modeLabel(actionsMode)+"…").Subtitle("按条件复制、替换、清除字段或修复乱码").Shortcut(rulesModifiers(), ui.KeyH).Disabled(off).OnClick(func() { a.openSheet(actionsMode) })
	m.Item(modeLabel(artworkMode)+"…").Shortcut(ui.Cmd|ui.Shift, ui.KeyP).Subtitle("选择同一张图片，或批量调整已有封面").Disabled(off).OnClick(func() { a.openSheet(artworkMode) })
	m.Separator()
	a.organizeGroups(m, off)
	m.Separator()
	m.Item("撤销草稿修改").Disabled(len(a.past) == 0 || a.writing.Peek()).Shortcut(ui.Cmd, ui.KeyZ).OnClick(func() { a.draftHistory(false) })
	m.Item("重做草稿修改").Disabled(len(a.future) == 0 || a.writing.Peek()).Shortcut(ui.Cmd, ui.KeyY).OnClick(func() { a.draftHistory(true) })
}

// Keep all commands reachable on small displays. F1, the main menu and
// the simple-mode guide draw from the same groups and bindings.
func (a *App) organizeGroups(m *ui.Menu, off bool) {
	for _, group := range a.organizeKeyGroups() {
		m.Submenu(group.name, func(sub *ui.Menu) {
			for _, k := range group.keys {
				sub.Item(k.name+"…").Shortcut(k.mods, k.key).Disabled(off).OnClick(k.run)
			}
		})
	}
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
	if mode == archiveMode && selection.n > 10000 {
		a.c.Toast("归档预览每次最多 10,000 首")
		return
	}
	if mode == quickMode {
		a.organizer.Set(&organizer{mode: mode})
		return
	}
	if mode == fingerprintMode && selection.n != 1 {
		a.c.Toast("声学识别每次只查询一首，请选中一首歌曲")
		return
	}
	if mode == exportMode {
		a.organizer.Set(&organizer{mode: mode, exportTargets: selection})
		return
	}
	if (mode == pasteMode || mode == albumMode || mode == discMode) && selection.n > 2000 {
		a.c.Toast("整专配对每次至多 2,000 首")
		return
	}
	ids := slices.AppendSeq(make([]int64, 0, selection.n), selection.ids)
	a.organizer.Set(&organizer{mode: mode, ids: ids})
}

func (a *App) organizeDialog(w *organizer, panel ui.Element) {
	if w.mode == discMode {
		a.discDialog(w, panel)
		return
	}
	if w.mode == sourceLyricsMode {
		a.sourceLyricsDialog(w, panel)
		return
	}
	if w.mode == releasesMode {
		a.releasesDialog(w, panel)
		return
	}
	if w.collection != nil {
		a.collectionDialog(w.collection, panel)
		return
	}
	panel.Style(s.Width(670), s.MaxWidth(s.Percent(93)), s.MaxHeight(s.Percent(91)), s.Gap(16), s.Padding(23), s.Radius(13), enter)
	close := func() { a.organizer.Set(nil) }
	dialogTitle("album", w.mode, close)
	switch w.mode {
	case archiveMode:
		a.archiveDialog(w, panel)
	case quickMode:
		a.quickTagDialog(panel)
	case fingerprintMode:
		a.fingerprintDialog(w, panel)
	case releaseArtMode:
		a.releaseArtDialog(w, panel)
	case cellsMode:
		a.gridDialog(w, panel)
	default:
		ui.Text(fmt.Sprintf("按列表顺序处理 %d 首歌曲", max(len(w.ids), w.exportTargets.n))).Style(subhead)
		a.trackTools(w, panel)
	}
}

func (a *App) trackTools(w *organizer, panel ui.Element) {
	c := &a.choices
	switch w.mode {
	case gainMode:
		a.gainDialog(w)
	case toneMode:
		a.toneDialog(w)
	case splitMode:
		a.splitDialog(w)
	case albumMode:
		a.albumSearch(w, panel, choice(a, &c.AlbumEmpty))
	case exportMode:
		a.exportDialog(w)
	case extractMode, renameMode:
		a.templateDialog(w)
	case numberMode:
		a.numberDialog(w)
	case pasteMode:
		text := ui.NewSignal(w.text)
		a.tracklistImport(w, text)
		ui.TextArea(text).Label("曲目表原文").Placeholder("DISC 1\n01. Artist - Title 03:45\n02. Another song\nVocal：歌手\nArrange：编曲者").Style(fieldStyle, s.Height(285), s.LineHeight(1.45)).AutoFocus()
		empty := choice(a, &c.PasteEmpty)
		ui.Checkbox(empty, "只填入空字段")
		a.organizerPreview(w, func(o *planOptions) error {
			o.empty, o.text = empty.Peek(), text.Peek()
			return nil
		})
	case folderMode:
		ui.Text("查找同目录的 cover、folder、front 或 album 图片。歌曲在 CD1、Disc 2 等目录时，也会查找上一级。").Style(label, s.MaxLines(3), s.LineHeight(1.6))
		empty := choice(a, &c.FolderEmpty)
		ui.Checkbox(empty, "只填入空字段")
		a.organizerPreview(w, func(o *planOptions) error {
			o.empty = empty.Peek()
			return nil
		})
	}
}

func (a *App) organizerPreview(w *organizer, configure func(*planOptions) error) {
	ui.Row().Style(s.Gap(9)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("table-2", "识别并预览", func() {
			o := planOptions{ids: w.ids, mode: w.mode, returnTo: w}
			if err := configure(&o); err != nil {
				a.notice(err)
				return
			}
			w.text, w.playlistDir = o.text, o.playlistDir
			a.organizer.Set(nil)
			a.preparePlan(o)
		}, nil)
	})
}

func (a *App) exportDialog(w *organizer) {
	c := &a.choices
	close := func() { a.organizer.Set(nil) }
	words, art := choice(a, &c.ExportWords), choice(a, &c.ExportArt)
	format := ui.NewSignal(c.ExportFormat)
	if a.hideEcho.Peek() && neutralFormat(c.ExportFormat) != c.ExportFormat {
		format.Set("原文")
	}
	remember(a, format, &c.ExportFormat)
	ui.Text("从磁盘读取歌词和封面，未保存的草稿不参与导出。遇到重名文件会自动加序号。").Style(label, s.MaxLines(2))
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
			if !art.Get() {
				return "请至少选择歌词或主封面。"
			}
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
}
