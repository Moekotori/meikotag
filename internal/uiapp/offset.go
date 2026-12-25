package uiapp

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

func offsetPatch(tags media.Tags, keys []string, delta int64) (media.Patch, error) {
	patch := media.Patch{Tags: media.Tags{}}
	for _, k := range keys {
		for i, v := range tags[k] {
			kind := lyrics.Detect(v)
			if kind == "纯文本" || kind == "空白" {
				continue
			}
			moved, err := lyrics.Shift(v, delta)
			if err != nil {
				return media.Patch{}, fmt.Errorf("%s · %w", lyricName(k), err)
			}
			if len(patch.Tags[k]) == 0 {
				patch.Tags[k] = append([]string(nil), tags[k]...)
			}
			patch.Tags[k][i] = moved
		}
	}
	return patch, patch.Validate()
}

func (a *App) offsetDialog(e *editor, panel ui.Element) {
	panel.Style(s.Width(418), s.Padding(22), s.Gap(15), s.Radius(14), enter)
	dialogTitle("clock-3", "调整歌词时间", func() { a.timeEdit.Set(nil) })
	delta := ui.NewSignal("")
	all := choice(a, &a.choices.OffsetAll)
	key := e.lyricKey.Peek()
	ui.Text("当前轨道 · " + lyricName(key)).Style(label)
	parse := func(value string) (int64, bool) {
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		return n, err == nil && n >= -86400000 && n <= 86400000
	}
	disabled := func() bool {
		n, ok := parse(delta.Get())
		return !ok || n == 0
	}
	apply := func() {
		amount, ok := parse(delta.Peek())
		if !ok || amount == 0 {
			return
		}
		tags := e.allTags()
		keys := []string{key}
		if all.Peek() {
			keys = tags.LyricsKeys()
		}
		p, err := offsetPatch(tags, keys, amount)
		if err != nil {
			a.notice(err)
			return
		}
		if p.Empty() {
			a.c.Toast("所选歌词没有可调整的时间戳")
			return
		}
		a.timeEdit.Set(nil)
		a.apply(e, p)
		a.c.Toast(fmt.Sprintf("已调整 %d 条轨道  ·  %d ms", len(p.Tags), amount))
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		step := func(ms int64) { n, _ := parse(delta.Peek()); delta.Set(strconv.FormatInt(n+ms, 10)) }
		action("", "−10", button, func() { step(-10) })
		ui.TextInput(delta).Placeholder("0").OnSubmit(apply).Label("偏移毫秒数").Style(fieldStyle, grow).AutoFocus()
		ui.Text("ms").Style(label)
		action("", "+10", button, func() { step(10) })
	})
	ui.Text(func() string {
		n, ok := parse(delta.Get())
		if !ok && delta.Get() != "" && delta.Get() != "-" && delta.Get() != "+" {
			return "请输入一天以内的整数毫秒数"
		}
		if n > 0 {
			return fmt.Sprintf("歌词延后 %d 毫秒", n)
		}
		if n < 0 {
			return fmt.Sprintf("歌词提前 %d 毫秒", -n)
		}
		return "正数延后，负数提前"
	}).Style(caption)
	ui.Checkbox(all, "一起调整本曲的所有时间轴").Tooltip("原文、翻译、罗马音等同步调整，纯文本保持原样")
	ui.Row().Style(s.Gap(10), s.Justify(s.End)).Children(func() {
		action("", "取消", button, func() { a.timeEdit.Set(nil) })
		dialogAction("", "应用到草稿", apply, disabled)
	})
}
