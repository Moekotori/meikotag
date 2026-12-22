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
	exportTargets trackSet
	mode          string
	ids           []int64
	text          string
	empty         bool
}

func (a *App) organizeDisabled() bool {
	return a.querying.Peek() || a.writing.Peek() || a.scanning.Peek() || a.active.Peek() == 0 || a.multi.Peek() && ui.Untrack(a.numChecked) == 0
}

func (a *App) organizeMenu(m *ui.Menu) {
	off := a.organizeDisabled()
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
	if w.mode == albumMode {
		a.albumSearch(w, panel, empty)
		return
	}
	if w.mode == exportMode {
		words, art := ui.NewSignal(true), ui.NewSignal(true)
		ui.Text("导出文件中已保存的内容，保留歌词各轨及原始图片。重名自动追加序号。").Style(label, s.MaxLines(2))
		ui.Row().Style(s.Gap(24)).Children(func() { ui.Checkbox(words, "所有歌词轨"); ui.Checkbox(art, "主封面") })
		ui.Row().Style(s.Gap(9)).Children(func() {
			ui.Spacer()
			action("", "取消", button, close)
			action("download", "选择目录并导出", primary, func() {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择导出文件夹", Directory: true})
				if err != nil {
					a.notice(err)
					return
				}
				if len(dirs) == 0 || !a.canWrite() {
					return
				}
				close()
				a.runJob(job{batchPanel: batchPanel{targets: w.exportTargets}, output: dirs[0], exportWords: words.Peek(), exportArt: art.Peek()})
			}).Disabled(func() bool { return !art.Get() && !words.Get() })
		})
		return
	}
	text := ui.NewSignal(w.text)
	firstTrack, disc := ui.NewSignal("1"), ui.NewSignal("1")
	autoDisc, totals := ui.NewSignal(true), ui.NewSignal(false)
	switch w.mode {
	case pasteMode:
		ui.Text("粘贴官网曲目、Markdown 表格或多行署名。支持 DISC、Vocal、作曲、原曲和編曲等字段。").Style(caption, s.MaxLines(2))
		ui.TextArea(text).Label("曲目表原文").Placeholder("DISC 1\n01. Artist - Title 03:45\n02. Another song\nVocal：歌手\nArrange：编曲者").Style(fieldStyle, s.Height(285), s.LineHeight(1.45)).AutoFocus()
	case folderMode:
		ui.Text("按 cover、folder、front、album 查找同目录图片。CD1、Disc 2 等目录还会查找上一级。仅预览不会改动音频。").Style(label, s.MaxLines(3), s.LineHeight(1.6))
	case extractMode, renameMode:
		pattern := "{音轨号:02} - {艺术家} - {曲名}"
		if w.mode == renameMode {
			pattern = "{艺术家} - {曲名}"
		}
		text.Set(pattern)
		ui.TextInput(text).Label("文件名模板").Style(fieldStyle).AutoFocus()
		ui.Text("可用 {曲名}、{艺术家}、{专辑}、{音轨号:02}、{碟号}、{年份} 等，省略扩展名。").Style(caption, s.MaxLines(2))
		ui.Row().Style(s.Gap(6)).Children(func() {
			for _, t := range []string{"{艺术家} - {曲名}", "{音轨号:02}. {曲名}", "{碟号}-{音轨号:02} {曲名}"} {
				action("", t, ghost, func() { text.Set(t) }).Style(smallStyle, s.Background(soft))
			}
		})
		if w.mode == renameMode {
			ui.Text("预览时跳过重名、已有草稿和 ECHO 关联文件。确认后直接更名，不会改动外置歌词。").Style(label, s.TextColor(amber), s.MaxLines(3))
		}
	case numberMode:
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
			o := planOptions{ids: w.ids, mode: w.mode, empty: empty.Peek(), text: text.Peek(), byDisc: autoDisc.Peek(), totals: totals.Peek()}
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
