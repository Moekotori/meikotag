package uiapp

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/organize"
)

func (a *App) templateDialog(w *organizer) {
	c := &a.choices
	var playlistDir *ui.Signal[string]
	var conditional, empty *ui.Signal[bool]
	text := ui.NewSignal("")
	pattern := "{音轨号:02} - {艺术家} - {曲名}"
	last := &c.ExtractPattern
	if w.mode == renameMode {
		pattern = "{艺术家} - {曲名}"
		last = &c.RenamePattern
		playlistDir = ui.NewSignal(first(w.playlistDir, c.PlaylistDir))
		remember(a, playlistDir, &c.PlaylistDir)
		conditional = choice(a, &c.RenameConditional)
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
		ui.Checkbox(conditional, "使用条件模板").Tooltip("例如 [{音轨号:02} - ]{专辑艺术家|艺术家} - {曲名}。缺字段时省略方括号整段，竖线分隔候补字段。")
		a.renameCompanions(playlistDir)
	} else {
		empty = choice(a, &c.ExtractEmpty)
		ui.Checkbox(empty, "只填入空字段")
	}
	a.organizerPreview(w, func(o *planOptions) error {
		o.text = text.Peek()
		var err error
		if w.mode == renameMode {
			o.playlistDir = playlistDir.Peek()
			if conditional.Peek() {
				o.pattern, err = organize.CompileConditionalName(o.text)
				return err
			}
		} else {
			o.empty = empty.Peek()
		}
		o.pattern, err = organize.Compile(o.text, w.mode == extractMode)
		return err
	})
}

func (a *App) renameCompanions(playlistDir *ui.Signal[string]) {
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

type numberRange struct{ min, max int }

var (
	trackStart = numberRange{0, 9999}
	discStart  = numberRange{1, 999}
)

func (r numberRange) parse(value string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	return n, err == nil && len(value) <= 16 && n >= r.min && n <= r.max
}

func (r numberRange) valid(value string) bool {
	_, ok := r.parse(value)
	return ok
}

func (a *App) numberDialog(w *organizer) {
	c := &a.choices
	firstTrack, disc := ui.NewSignal(c.Start), ui.NewSignal(c.Disc)
	autoDisc, totals := choice(a, &c.ByDisc), choice(a, &c.Totals)
	rememberValid(a, firstTrack, &c.Start, trackStart.valid)
	rememberValid(a, disc, &c.Disc, discStart.valid)
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text("起始音轨").Style(label)
		ui.TextInput(firstTrack).Label("输入起始音轨").Style(fieldStyle, grow)
		ui.Text("默认碟号").Style(label)
		ui.TextInput(disc).Label("输入默认碟号").Style(fieldStyle, grow)
	})
	ui.Checkbox(autoDisc, "按 CD / Disc 文件夹或现有碟号分别编号")
	ui.Checkbox(totals, "用所选曲目统计每碟总音轨数和整专总碟数")
	a.organizerPreview(w, func(o *planOptions) error {
		var ok bool
		if o.start, ok = trackStart.parse(firstTrack.Peek()); !ok {
			return fmt.Errorf("起始音轨须为 %d–%d 的整数", trackStart.min, trackStart.max)
		}
		if o.disc, ok = discStart.parse(disc.Peek()); !ok {
			return fmt.Errorf("默认碟号须为 %d–%d 的整数", discStart.min, discStart.max)
		}
		o.byDisc, o.totals = autoDisc.Peek(), totals.Peek()
		return nil
	})
}
