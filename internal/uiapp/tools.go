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
				a.ask("恢复备份？", "将恢复上一次保存前的完整音频文件。", "恢复", func() { a.undo(r.ID, e.receipt) })
			}).Disabled(func() bool { return a.dirty.Has(r.ID) })
		} else {
			ui.Text("暂无可恢复的备份").Style(caption)
		}
	})
}
