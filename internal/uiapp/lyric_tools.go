package uiapp

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

type lyricImport struct {
	lanes     map[string]string
	files     []string
	ambiguous *lyrics.Document
	key       string
}

var deskLanes = []string{lyrics.Main, lyrics.Trans, lyrics.Roman, lyrics.Kana, lyrics.Word}
var outputKind = []string{"LRC", "增强 LRC", lyrics.EchoJSON, "TTML", "YRC", "QRC", "KRC", "SRT", "VTT", "TXT"}

func (d *lyricDesk) importMenu(m *ui.Menu) {
	for _, k := range deskLanes {
		if !d.main() && k != lyrics.Main {
			continue
		}
		m.Item(lyricName(k)).OnClick(func() { d.choose(k, "") })
	}
	m.Submenu("按编码导入原文", func(sub *ui.Menu) {
		encodingMenu(sub, func(name string) { d.choose(lyrics.Main, name) })
	})
	m.Separator()
	m.Item("粘贴或编辑源文…").OnClick(func() { d.sourceOpen.Set(true) })
	if d.file != nil {
		return
	}
	if files := d.e.sidecars.Peek(); len(files) > 0 {
		m.Separator()
		m.Submenu("同名歌词", func(sub *ui.Menu) {
			if d.main() {
				sidecarMenu(sub, files, d.loadSidecars)
				return
			}
			for _, path := range files {
				sub.Item(filepath.Base(path)).OnClick(func() { d.drop([]string{path}) })
			}
		})
	}
}
func (d *lyricDesk) loadSidecars(paths []string) {
	if len(paths) == 1 {
		d.loadFiles(paths, lyrics.CompanionIn(paths[0], d.e.sidecars.Peek()), "")
		return
	}
	d.loadFiles(paths, "", "")
}
func (d *lyricDesk) choose(key, charset string) {
	path := d.a.chooseFile("导入"+lyricName(key), lyrics.Extensions)
	if path != "" {
		d.loadFiles([]string{path}, key, charset)
	}
}
func (d *lyricDesk) drop(paths []string) {
	if len(paths) == 0 || len(paths) > len(deskLanes)+1 {
		d.a.c.Toast("请拖入当前歌曲的歌词")
		return
	}
	d.loadFiles(paths, "", "")
}
func (d *lyricDesk) loadFiles(paths []string, key, charset string) {
	go func() {
		p := &lyricImport{lanes: map[string]string{}}
		_, err := readCompanions(d.a.ctx, paths, key, charset, p)
		d.a.c.Post(func() {
			if d.a.studio.Peek() != d {
				return
			}
			if err != nil {
				d.a.notice(err)
				return
			}
			if !d.main() && (len(p.lanes) > 1 || p.lanes[lyrics.Main] == "") {
				d.a.c.Toast("当前轨道只接受一份原文")
				return
			}
			if p.ambiguous != nil {
				d.a.chooseLyricEncoding(*p.ambiguous, func(chosen lyrics.Document) {
					if d.a.studio.Peek() != d {
						return
					}
					p.lanes[p.key] = chosen.Text
					p.files[0] = lyricName(p.key) + "   ·   " + filepath.Base(paths[0]) + "   ·   " + chosen.Encoding
					p.ambiguous = nil
					d.reviewImport(p)
				})
				return
			}
			d.reviewImport(p)
		})
	}()
}

func (d *lyricDesk) reviewImport(p *lyricImport) {
	// Only an empty song and a single original need no replacement or
	// alignment decision. Loading still creates a normal undo step.
	if d.file == nil && d.main() && !d.changed() && d.book.Source == "空白" &&
		d.initial == d.e.fields.Peek() && len(d.e.values(d.e.initialLyricKey())) == 0 &&
		len(p.files) == 1 && len(p.lanes) == 1 && p.lanes[lyrics.Main] != "" {
		if err := d.loadLanes(p.lanes, false); err != nil {
			d.a.notice(err)
		}
		return
	}
	d.importing.Set(p)
}

func (d *lyricDesk) importDialog(p *lyricImport, panel ui.Element) {
	panel.Style(s.Width(510), s.Padding(23), s.Gap(14), s.Radius(14), enter)
	dialogTitle("upload", "导入歌词", func() { d.importing.Set(nil) })
	for _, name := range p.files {
		ui.Text(name).Style(label).Tooltip(name)
	}
	byIndex := choice(d.a, &d.a.choices.ByIndex)
	if len(p.lanes) > 1 || p.lanes[lyrics.Main] == "" {
		ui.Checkbox(byIndex, "按行号对齐，忽略附加轨的时间")
		ui.Text("默认按相同时间对齐，纯文本按行号对齐。").Style(caption)
	}
	if d.file != nil || d.changed() || len(d.e.values(d.e.initialLyricKey())) > 0 {
		ui.Text("将替换对应轨道，可撤销。").Style(caption)
	}
	ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
		action("", "取消", button, func() { d.importing.Set(nil) })
		dialogAction("", "载入编辑器", func() {
			if err := d.loadLanes(p.lanes, byIndex.Peek()); err != nil {
				d.a.notice(err)
				return
			}
			d.importing.Set(nil)
		}, nil)
	})
}

// Stage every selected track as a single undoable operation. A mismatch
// on any track leaves the original sheet and its history untouched.
func (d *lyricDesk) loadLanes(lanes map[string]string, byIndex bool) error {
	var next *lyrics.Sheet
	if text := lanes[lyrics.Main]; text != "" {
		var err error
		next, err = d.book.ReplaceMain(text)
		if err != nil {
			return err
		}
	} else {
		next = d.book.Clone()
	}
	for _, k := range deskLanes[1:] {
		if raw := lanes[k]; raw != "" {
			if err := next.Attach(k, raw, byIndex); err != nil {
				return err
			}
		}
	}
	d.replaceSheet(next)
	d.loaded = true
	d.current.Set(0)
	d.word.Set(0)
	d.mark(true, true)
	d.visible(0)
	return nil
}

func (d *lyricDesk) exportMenu(m *ui.Menu) {
	d.a.lyricFormatMenu(m, d.export)
}

func (a *App) lyricFormatMenu(m *ui.Menu, choose func(string)) {
	for _, kind := range outputKind {
		if kind == lyrics.EchoJSON && a.hideEcho.Peek() {
			continue
		}
		item := m.Item(kind)
		if kind == "KRC" || kind == "QRC" {
			item.Subtitle("明文")
		}
		item.OnClick(func() { choose(kind) })
	}
	for _, group := range []string{"逐字与多轨", "更多字幕", "歌词文档与标签"} {
		m.Submenu(group, func(sub *ui.Menu) {
			for _, kind := range lyrics.ExtraFormats() {
				category, hint := "更多字幕", ""
				switch kind {
				case "LQE":
					category, hint = "逐字与多轨", "Lyricify · 逐字、翻译和罗马音"
				case "LYS":
					category, hint = "逐字与多轨", "Lyricify · 逐字与和声"
				case "LYL":
					category, hint = "逐字与多轨", "Lyricify · 行起止时间"
				case "TRC", "SPL":
					category, hint = "逐字与多轨", "逐字时间"
				case "KSC":
					category, hint = "逐字与多轨", "逐字时长 · 间隙计入前一词"
				case "Lyrics JSON", "Lyrics YAML":
					category, hint = "歌词文档与标签", "逐行和逐字起止时间"
				case "LAB":
					category, hint = "歌词文档与标签", "秒数标签 · 制表符分隔"
				case "ASS":
					hint = "卡拉 OK 逐字 · 10 毫秒精度"
				case "SUB":
					hint = "SubViewer 2.0"
				case "MicroDVD":
					hint = ".sub · 30 帧/秒"
				case "MPL2":
					hint = "100 毫秒精度"
				case "YTT", "JSON3":
					hint = "字幕与逐字起点"
				}
				if category != group {
					continue
				}
				item := sub.Item(kind)
				if hint != "" {
					item.Subtitle(hint)
				}
				item.OnClick(func() { choose(kind) })
			}
		})
	}
}
func (d *lyricDesk) export(format string) {
	d.confirmFormat(format, func() { d.exportAs(format) })
}
func (d *lyricDesk) confirmFormat(format string, fn func()) {
	if losses := d.book.Losses(format); len(losses) > 0 {
		d.a.ask("以 "+format+" 导出？", "此副本可能缺少"+strings.Join(losses, "、")+"。当前工作台和原文件会保留。", "继续导出", fn)
		return
	}
	fn()
}
func (d *lyricDesk) exportAs(format string) {
	if format == lyrics.EchoJSON {
		d.saveEcho(nil)
		return
	}
	text, err := d.book.Render(format)
	if err != nil {
		d.a.notice(err)
		return
	}
	ext := lyrics.Extension(format)
	src := d.sourcePath()
	stem := lyrics.Stem(src)
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: d.a.win, Title: "导出 " + format, DefaultPath: stem + "." + ext, Filters: []mygo.FileFilter{{Name: format, Extensions: []string{ext}}}})
	if err != nil || path == "" {
		d.a.notice(err)
		return
	}
	d.a.exportLyricFile(path, text, nil)
}

func (d *lyricDesk) replaceDialog(panel ui.Element) {
	panel.Style(s.Width(465), s.Padding(22), s.Gap(14), s.Radius(14), enter)
	dialogTitle("replace", "查找和替换", func() { d.replace.Set(false) })
	key := ui.NewSignal(lyrics.Main)
	options := deskLanes[:4]
	if !d.main() {
		options = options[:1]
	} else {
		key = choice(d.a, &d.a.choices.ReplaceLane)
	}
	ui.SelectNamed(key, options, lyricName).Label("替换范围").Style(s.Height(34))
	find := ui.NewSignal(d.search.Peek())
	sub := ui.NewSignal("")
	ui.TextInput(find).Placeholder("查找内容").Label("查找内容").Style(fieldStyle).Focus()
	ui.TextInput(sub).Placeholder("替换为，留空表示删除").Label("替换为").Style(fieldStyle)
	ui.Text("按字面匹配，区分大小写。只替换文字，保留原有行时间。").Style(caption)
	ui.Row().Style(s.Gap(9)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { d.replace.Set(false) })
		dialogAction("", "全部替换", func() {
			old, repl, lane := find.Peek(), sub.Peek(), key.Peek()
			if old == "" || old == repl {
				return
			}
			if d.book.Blocked(lane) {
				d.a.c.Toast("请先对齐这一条轨道")
				return
			}
			n := 0
			ok := d.mutate(func(b *lyrics.Sheet) error {
				size := 0
				for i, c := range b.Cues {
					v := c.Value(lane)
					k := strings.Count(v, old)
					size += len(v) + k*(len(repl)-len(old))
					if size > lyrics.MaxBytes {
						return fmt.Errorf("替换结果超过 4 MiB")
					}
					if k != 0 {
						n += k
						b.Cues[i].Set(lane, strings.ReplaceAll(v, old, repl))
					}
				}
				if n == 0 {
					return fmt.Errorf("没有找到匹配内容")
				}
				return nil
			})
			if ok {
				d.replace.Set(false)
				d.search.Set(old)
				d.a.c.Toast(fmt.Sprintf("已替换 %d 处", n))
			}
		}, func() bool { return find.Get() == "" || find.Get() == sub.Get() })
	})
}
func (d *lyricDesk) adjustDialog(panel ui.Element) {
	panel.Style(s.Width(465), s.Padding(22), s.Gap(14), s.Radius(14), enter)
	dialogTitle("timer", "调整歌词时间", func() { d.adjust.Set(false) })
	start := ui.NewSignal("1")
	end := ui.NewSignal(strconv.Itoa(len(d.book.Cues)))
	delta := ui.NewSignal("0")
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Text("从").Style(label)
		ui.TextInput(start).Label("起始行").Style(fieldStyle, grow)
		ui.Text("行到").Style(label)
		ui.TextInput(end).Label("截止行").Style(fieldStyle, grow)
		ui.Text("行").Style(label)
		action("", "当前行起", ghost, func() { start.Set(strconv.Itoa(d.current.Peek() + 1)); end.Set(strconv.Itoa(len(d.book.Cues))) }).Style(smallStyle)
	})
	ui.Row().Style(s.Gap(8)).Children(func() {
		adjust := func(n int) { v, _ := strconv.Atoi(delta.Peek()); delta.Set(strconv.Itoa(v + n)) }
		action("", "−100", button, func() { adjust(-100) })
		ui.TextInput(delta).Label("调整毫秒数").Style(fieldStyle, grow)
		ui.Text("ms").Style(label)
		action("", "+100", button, func() { adjust(100) })
	})
	ui.Text("正数推迟，负数提前。逐字和附加轨一起移动，未打轴的行保留。").Style(s.TextColor(muted), s.LineHeight(1.55), s.FontSize(13))
	ui.Row().Style(s.Gap(9), s.Justify(s.End)).Children(func() {
		action("", "取消", button, func() { d.adjust.Set(false) })
		dialogAction("", "应用偏移", func() {
			from, _ := strconv.Atoi(start.Peek())
			to, _ := strconv.Atoi(end.Peek())
			ms, e := strconv.ParseInt(delta.Peek(), 10, 32)
			if e != nil || ms == 0 {
				d.a.c.Toast("请填写非零毫秒数")
				return
			}
			if d.mutate(func(b *lyrics.Sheet) error { return b.Shift(from-1, to, ms) }) {
				d.adjust.Set(false)
			}
		}, nil)
	})
}
