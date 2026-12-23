package uiapp

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/width"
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
			a.quickTagMenu(m, a.organizeDisabled())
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
			m.Item("从文件名填空").Disabled(e.lyricsOnly || e.stale).OnClick(func() {
				hint := suggestFilename(e.record.Path).blanks(e)
				if hint == (filenameHint{}) {
					a.c.Toast("没有可从文件名填入的空字段")
					return
				}
				a.fillFilename(e, hint)
			})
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
			if r.Format == media.RawDSD || r.Format == media.RawPCM {
				a.rawStreamControls(e)
			}
		}
		if keys := r.EmbeddedFields(); keys != "" && !r.ExternalTags() {
			field("文件内标签", embeddedLabel(keys))
		}
		field("文件格式", r.Format)
		if v := r.ID3Version(); v != 0 && !e.lyricsOnly {
			field("标签版本", fmt.Sprintf("ID3v2.%d", v))
			action("file-text", "检查兼容性并转换到 ID3v2."+fmt.Sprint(7-v), button, func() { a.convertID3(e, 7-v) }).Disabled(func() bool { return a.dirty.Has(r.ID) || a.writing.Get() }).Tooltip("请先保存或撤销草稿。确认转换前会检查字段、日期、角色与图片。")
		}
		field("编码", r.Codec)
		field("音频规格", quality(r.Summary))
		if r.Kbps > 0 {
			field("比特率", fmt.Sprintf("%d kbps", r.Kbps))
		}
		if r.Channels > 0 {
			field("声道", fmt.Sprintf("%d", r.Channels))
		}
		if r.Millis > 0 {
			duration := timeCode(r.Millis)
			if r.Format == "AC4" && r.Size > 1<<20 {
				duration = "约 " + duration
			}
			field("时长", duration)
		}
		field("文件大小", bytesLabel(r.Size))
		field("修改时间", time.Unix(0, r.Modified).Format("2006-01-02  15:04:05"))
		ui.Box().Style(rule)
		if e.receipt.Backup != "" {
			ui.Text("上次保存的备份").Style(subhead)
			ui.Text(e.receipt.Backup).Style(s.FontSize(13), s.TextColor(muted), s.LineHeight(1.5))
			action("history", "恢复上次保存前的文件", button, func() {
				a.confirmRestore(r.ID, e.receipt)
			}).Disabled(func() bool { return a.dirty.Has(r.ID) })
		} else {
			ui.Text("暂无可恢复的备份").Style(caption)
		}
	})
}

func (a *App) rawStreamControls(e *editor) {
	pcm := e.record.Format == media.RawPCM
	if pcm {
		ui.Text("裸 PCM 试听").Style(subhead)
		ui.Text("仅适用于声道交错的原始采样。请按实际参数选择，避免噪声。保存后记入独立标签。").Style(caption)
	} else {
		ui.Text("裸 DSD 试听").Style(subhead)
		ui.Text("适用于按字节交错的裸流，请按源文件的实际参数选择。保存标签后会记住这些设置。").Style(caption)
	}
	choose := func(key, name string, opts []string, names map[string]string) {
		value := ui.NewSignal(firstValue(e.values(key)))
		ui.Row().Style(s.NoShrink(true), s.Gap(9)).Children(func() {
			ui.Text(name).Style(caption, s.Width(85))
			ui.SelectNamed(value, append([]string{""}, opts...), func(v string) string {
				if display := names[v]; display != "" {
					return display
				}
				if v == "" {
					return "请选择"
				}
				return v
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
	if pcm {
		hint := media.RawSampleHint(e.record.Path)
		if hint != "" {
			hint = "按后缀 · " + hint
		}
		choose("PCM_FORMAT", "采样格式", media.RawSampleFormats(), map[string]string{"": hint, "ALAW": "A-law", "MULAW": "μ-law"})
		choose("PCM_RATE", "采样率 · Hz", strings.Fields("8000 11025 12000 16000 22050 24000 32000 44100 48000 64000 88200 96000 176400 192000 352800 384000 705600 768000"), nil)
		choose("PCM_CHANNELS", "声道布局", strings.Fields("1 2 3 4 5 6 7 8 10 12 16 24 32"), map[string]string{"1": "单声道", "2": "立体声 · 左右交错"})
		ui.Text("S 为有符号整数，U 为无符号整数，F 为浮点。LE 为小端，BE 为大端。").Style(caption)
		ui.Box().Style(rule)
		return
	}
	choose("DSD_RATE", "采样率", []string{"2822400", "5644800", "11289600", "22579200"}, map[string]string{"2822400": "DSD64 · 2.8224 MHz", "5644800": "DSD128 · 5.6448 MHz", "11289600": "DSD256 · 11.2896 MHz", "22579200": "DSD512 · 22.5792 MHz"})
	choose("DSD_CHANNELS", "声道布局", []string{"1", "2"}, map[string]string{"1": "单声道", "2": "立体声 · 左右交错"})
	choose("DSD_LAYOUT", "位序", []string{"MSB", "LSB"}, map[string]string{"MSB": "高位在先 · MSB", "LSB": "低位在先 · LSB"})
	ui.Box().Style(rule)
}
