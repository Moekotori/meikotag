package uiapp

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/width"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func (a *App) quickTools(e *editor) {
	transform := func(fn func(string) string) {
		out := media.Tags{}
		for _, k := range append(slices.Clone(mainFields), extraFields...) {
			if k == "COMMENT" {
				continue
			}
			var values []string
			for _, v := range e.values(k) {
				if s := fn(v); s != "" {
					values = append(values, s)
				}
			}
			if !slices.Equal(values, e.values(k)) {
				out[k] = values
			}
		}
		if len(out) == 0 {
			a.c.Toast("没有需要整理的内容")
			return
		}
		a.apply(e, media.Patch{Tags: out})
	}
	ui.Row().Style(s.Margin(8, 0, 0, 0), s.NoShrink(true), s.Gap(8)).Children(func() {
		action("sliders-horizontal", "快速整理", ghost, nil).Style(smallStyle, s.Padding(0, 4), s.TextColor(blue)).Menu(func(m *ui.Menu) {
			tool := func(name string, fn func()) {
				m.Item(name).OnClick(fn)
			}
			tool("清理空格", func() { transform(func(v string) string { return strings.Join(strings.Fields(v), " ") }) })
			tool("全角转半角", func() { transform(width.Narrow.String) })
			tool("艺术家 → 专辑艺术家", func() {
				if v := e.values("ARTIST"); len(v) > 0 {
					a.apply(e, media.Patch{Tags: media.Tags{"ALBUMARTIST": v}})
				}
			})
			tool("互换曲名与艺术家", func() {
				a.apply(e, media.Patch{Tags: media.Tags{"TITLE": fieldValues("TITLE", strings.Join(e.values("ARTIST"), " / ")), "ARTIST": e.values("TITLE")}})
			})
			tool("从文件名填空", func() {
				q := match.FromTrack(media.Record{Summary: media.Summary{Path: e.record.Path}})
				v := media.Tags{}
				if len(e.values("TITLE")) == 0 && q.Title != "" {
					v["TITLE"] = []string{q.Title}
				}
				if len(e.values("ARTIST")) == 0 && q.Artist != "" {
					v["ARTIST"] = []string{q.Artist}
				}
				if len(v) == 0 {
					a.c.Toast("没有可从文件名填入的空字段")
					return
				}
				a.apply(e, media.Patch{Tags: v})
			})
		})
		ui.Show(func() bool { return a.dirty.Has(e.record.ID) }, func() {
			ui.Spacer()
			action("folder-open", "打开所在位置", ghost, a.reveal).Style(smallStyle, s.TextColor(muted))
		})
	})
}
func (a *App) fileInfo(e *editor) {
	r := e.record
	ui.ScrollView().Style(grow, s.Padding(18, 22), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text("文件信息").Style(subhead)
			ui.Spacer()
			action("folder-open", "打开所在位置", ghost, a.reveal).Style(smallStyle, s.TextColor(blue))
		})
		ui.Text(r.Path).Style(s.FontSize(14), s.TextColor(body), s.LineHeight(1.55)).Tooltip(r.Path)
		ui.Box().Style(rule)
		field := func(name, v string) {
			if v == "" {
				return
			}
			ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
				ui.Text(name).Style(caption, s.Width(85))
				ui.Text(v).Style(label, grow).Tooltip(v)
			})
		}
		if r.ExternalTags() {
			field("独立标签", media.TagPath(r.Path))
			ui.Text("移动或备份音频时，请一并保留同名 .meikotag 文件。").Style(caption)
			if r.Format == media.RawDSD {
				a.rawStreamControls(e)
			}
		}
		field("文件格式", r.Format)
		field("编码", r.Codec)
		field("音频规格", quality(r.Summary))
		if r.Kbps > 0 {
			field("比特率", fmt.Sprintf("%d kbps", r.Kbps))
		}
		if r.Channels > 0 {
			field("声道", fmt.Sprintf("%d", r.Channels))
		}
		if r.Millis > 0 {
			field("时长", timeCode(r.Millis))
		}
		field("文件大小", bytesLabel(r.Size))
		field("修改时间", time.Unix(0, r.Modified).Format("2006-01-02  15:04:05"))
		ui.Box().Style(rule)
		if e.receipt.Backup != "" {
			ui.Text("上次保存的备份").Style(subhead)
			ui.Text(e.receipt.Backup).Style(s.FontSize(13), s.TextColor(muted), s.LineHeight(1.5))
			action("history", "恢复上次保存前的文件", button, func() {
				desc := "将恢复上一次保存前的完整音频文件。"
				if r.ExternalTags() {
					desc = "仅恢复独立标签的上一版，音频文件不会改变。"
				}
				a.ask("恢复备份？", desc, "恢复", func() { a.undo(r.ID, e.receipt) })
			}).Disabled(func() bool { return a.dirty.Has(r.ID) })
		} else {
			ui.Text("暂无可恢复的备份").Style(caption)
		}
	})
}

func (a *App) rawStreamControls(e *editor) {
	ui.Text("裸 DSD 试听").Style(subhead)
	ui.Text("适用于按字节交错的裸流，请按源文件的实际参数选择。保存标签后会记住这些设置。").Style(caption)
	choose := func(key, name string, opts []string, names map[string]string) {
		value := ui.NewSignal(firstValue(e.values(key)))
		ui.Row().Style(s.NoShrink(true), s.Gap(9)).Children(func() {
			ui.Text(name).Style(caption, s.Width(85))
			ui.SelectNamed(value, append([]string{""}, opts...), func(v string) string {
				if v == "" {
					return "请选择"
				}
				return names[v]
			}).Label(name).OnChange(func() {
				if a.current.Peek() != e || a.writing.Peek() {
					return
				}
				a.player.reset()
				var values []string
				if v := value.Peek(); v != "" {
					values = []string{v}
				}
				a.set(e, key, values)
			}).Style(grow, s.Height(34))
		})
	}
	choose("DSD_RATE", "采样率", []string{"2822400", "5644800", "11289600", "22579200"}, map[string]string{"2822400": "DSD64 · 2.8224 MHz", "5644800": "DSD128 · 5.6448 MHz", "11289600": "DSD256 · 11.2896 MHz", "22579200": "DSD512 · 22.5792 MHz"})
	choose("DSD_CHANNELS", "声道布局", []string{"1", "2"}, map[string]string{"1": "单声道", "2": "立体声 · 左右交错"})
	choose("DSD_LAYOUT", "位序", []string{"MSB", "LSB"}, map[string]string{"MSB": "高位在先 · MSB", "LSB": "低位在先 · LSB"})
	ui.Box().Style(rule)
}
