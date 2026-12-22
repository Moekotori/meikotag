package uiapp

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/media"
)

func (a *App) inspector() {
	ui.Column().Style(s.NoShrink(true), s.Width(func() s.Length {
		w := a.c.Size().Get().Width
		return s.Px(max(399, min(680, w*.357)))
	}), s.BorderWidth(0, 0, 0, 1), s.BorderColor(line), s.Background(paper)).Children(func() {
		ui.DynamicOn(a.current.Get, func(e *editor) {
			if e == nil {
				ui.Column().Style(grow, s.Align(s.Center), s.Justify(s.Center), s.Gap(15), s.Padding(26)).Children(func() {
					ui.Show(func() bool { return a.failure.Get() != "" }, func() {
						icon("circle-alert", 32).Style(s.TextColor(amber))
						ui.Text("无法读取文件").Style(subhead)
						ui.Text(a.failure).Style(s.MaxLines(5), s.FontSize(13), s.TextColor(muted))
						action("refresh-cw", "重新读取", gentle, a.reload)
						action("folder-input", "重新关联文件…", button, a.relink)
						action("trash-2", "仅移除此条索引", ghost, func() { a.remove([]int64{a.active.Peek()}) })
					}, func() {
						ui.Show(func() bool { return a.active.Get() != 0 }, func() { ui.Spinner() }, func() {
							icon("tags", 34).Style(s.TextColor(muted))
							ui.Text("选择歌曲来编辑标签").Style(label)
						})
					})
				})
				return
			}
			ui.Column().Style(grow).IgnoreInput(a.writing).Children(func() {
				a.trackHero(e)
				a.tabs(e)
				ui.DynamicOn(func() string { return a.tab.Get() + "#" + strconv.Itoa(e.version.Get()) }, func(_ string) {
					ui.Column().Style(grow, panelIn).Children(func() {
						switch a.tab.Peek() {
						case "lyrics":
							a.lyricEditor(e)
						case "file":
							a.fileInfo(e)
						case "extra":
							a.moreFields(e)
						case "cover":
							a.artEditor(e)
						case "echo":
							if len(e.echo) > 0 {
								a.echoDetail(e)
							} else {
								a.basic(e)
							}
						default:
							a.basic(e)
						}
					})
				})
				a.editorActions(e)
			})
		})
	})
}
func (a *App) trackHero(e *editor) {
	r := e.record
	small := func() bool { return a.c.Size().Get().Height < 790 }
	ui.Column().Style(s.NoShrink(true), s.Padding(11, 21, 9, 21), s.Gap(13), s.When(small, s.Padding(6, 17, 4, 17), s.Gap(7))).Children(func() {
		ui.Row().Style(s.Gap(2)).Children(func() {
			ui.Text("编辑标签").Style(subhead, s.FontSize(16))
			ui.Spacer()
			tool("image", "选择封面", func() { a.pickCover(e) })
			tool("refresh-cw", "重新读取  ·  F5", a.reload)
			vline(15).Style(s.Margin(0, 4))
			ui.Button("").Label("联网补全").Tooltip("联网补全  ·  Ctrl+M").OnClick(a.matchCurrentTab).Style(gentle, s.Padding(0, 9), s.Gap(6), s.TextColor(blue), s.FontSize(13), s.Height(32)).Children(func() {
				icon("cloud-download", 17)
				ui.Text(func() string {
					switch a.tab.Get() {
					case "lyrics":
						return "补全歌词"
					case "cover":
						return "补全封面"
					}
					return "联网补全"
				}).Style(s.NoWrap(true))
			})
			tool("chevron-down", "选择补全范围", nil).Style(s.Width(24), s.TextColor(blue)).Menu(func(m *ui.Menu) {
				for _, opt := range scopes {
					m.Item(opt.name).OnClick(func() { a.startMatch(opt.id) })
				}
			})
			tool("ellipsis", "文件操作", nil).Style(s.AlignSelf(s.Start)).Menu(func(m *ui.Menu) {
				m.Item("在文件夹中显示").OnClick(a.reveal)
				m.Item("重新读取文件").Shortcut(0, ui.KeyF5).OnClick(a.reload)
				m.Item("恢复上次保存前的文件").Disabled(e.receipt.Backup == "" || !e.patch.Empty()).OnClick(func() {
					a.ask("恢复备份？", "将恢复上一次保存前的完整音频文件。", "恢复", func() { a.undo(r.ID, e.receipt) })
				})
				m.Separator()
				m.Item("查看技术信息").OnClick(func() { a.tab.Set("file") })
				m.Item("从曲库移除").Danger().OnClick(func() { a.remove([]int64{r.ID}) })
			})
		})
		ui.Row().Style(s.Gap(16), panelIn).Children(func() {
			ui.Dynamic(func() {
				b, size := e.cover.Get(), float32(82)
				if small() {
					size = 62
				}
				albumImage(b, size, 5).Style(s.Cursor(s.CursorPointer), s.Hover(s.Scale(1.035)), move, appear).OnClick(func() { a.tab.Set("cover") }).Tooltip("查看或更换封面")
			})
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text(func() string {
					e.fields.Get()
					name := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
					if len(e.echo) != 0 {
						name = first(e.echo[0].Tags.First("TITLE"), name)
					}
					return first(firstValue(e.values("TITLE")), name)
				}).Style(title, s.FontSize(21), s.LetterSpacing(-.25), s.When(small, s.FontSize(18))).Tooltip(r.Path)
				ui.Text(func() string {
					e.fields.Get()
					return byline(strings.Join(e.values("ARTIST"), " / "), firstValue(e.values("ALBUM")))
				}).Style(label, s.FontSize(13.5), s.TextColor(muted))
				info := []string{r.Format}
				if v := quality(r.Summary); v != "" {
					info = append(info, v)
				}
				if r.Kbps != 0 {
					info = append(info, fmt.Sprintf("%d kbps", r.Kbps))
				}
				if r.Millis > 0 {
					info = append(info, timeCode(r.Millis))
				}
				info = append(info, bytesLabel(r.Size))
				ui.Text(strings.Join(info, "  ·  ")).Style(caption, figures, s.FontSize(11.5), s.TextColor(muted)).Tooltip(strings.Join(info, " · "))
			})
		})
		if r.ExternalTags() {
			ui.Text("写入同名 .meikotag 独立标签，原文件保持不变").Style(caption, s.TextColor(blue)).Tooltip(media.TagPath(r.Path))
		}
		if e.stale {
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Text("文件已在外部更改").Style(caption, s.TextColor(danger))
				action("", "核对草稿", gentle, func() { a.conflict.Set(e) }).Style(smallStyle)
			})
		}
	})
}
func firstValue(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}
func (a *App) tabs(e *editor) {
	items := []scopeChoice{{"tags", "标签"}, {"extra", "扩展"}, {"lyrics", "歌词"}, {"cover", "封面"}, {"file", "文件"}}
	if len(e.echo) > 0 {
		items = append(items, scopeChoice{"echo", "ECHO"})
	}
	ui.Row().Style(rowline, s.Padding(0, 8), s.NoShrink(true)).Children(func() {
		tabStrip(items, func() string {
			v := a.tab.Get()
			if v == "echo" && len(e.echo) == 0 {
				return "tags"
			}
			return v
		}, a.tab.Set, 62)
	})
}
func (a *App) editorActions(e *editor) {
	ui.Row().Style(before, s.Height(66), s.Padding(0, 19), s.NoShrink(true), s.Gap(10)).Children(func() {
		ui.Column().Style(grow, s.Gap(3)).Children(func() {
			ui.Text(func() string {
				e.fields.Get()
				n := len(e.patch.Tags)
				if e.patch.ChangeCover {
					n++
				}
				if n == 0 {
					return "没有未保存的修改"
				}
				return fmt.Sprintf("已修改 %d 项", n)
			}).Style(caption, s.TextColor(body), s.When(func() bool { return a.dirty.Has(e.record.ID) }, s.TextColor(blue)))
			ui.Text(func() string {
				if a.backup.Get() {
					return "保留上一版备份"
				}
				return "备份已关闭"
			}).Style(caption, s.FontSize(11.5))
		})
		action("", "撤销", ghost, a.reload).Disabled(func() bool { return !a.dirty.Has(e.record.ID) })
		action("save", "保存标签", primary, a.save).Style(s.Height(36), s.Padding(0, 15), s.FontSize(13)).Disabled(func() bool { return !a.dirty.Has(e.record.ID) || e.stale || a.scanning.Get() }).Tooltip("写入音频文件  ·  Ctrl+S")
	})
}
func (a *App) field(e *editor, k string, paired bool) {
	text := ui.NewSignal(fieldText(k, e.values(k)))
	edited := func() bool { e.fields.Get(); _, ok := e.patch.Tags[k]; return ok }
	change := func() {
		values := fieldValues(k, text.Peek())
		if len(e.record.Tags[k]) > 1 && !media.IsLyrics(k) {
			values = echo.Split(text.Peek())
		}
		a.set(e, k, values)
	}

	// The value and its label stay aligned when the restore button appears.
	multiline := k == "COMMENT" || strings.Contains(text.Peek(), "\n")
	w := float32(86)
	if paired {
		w = 52
	}
	if !slices.Contains(mainFields, k) {
		w = 124
	}
	rowStyle := s.Of(grow, rowline, s.Height(48), s.Gap(3), s.Padding(0, 0, 0, 2),
		s.Hover(s.BorderColor(edge)), s.When(edited, s.BorderColor(blue.Alpha(.48))),
		s.FocusWithin(s.BorderColor(blue)), wash)
	if multiline {
		rowStyle = s.Of(rowStyle, s.Height(76), s.Align(s.Start))
	}
	ui.Row().Style(rowStyle).Children(func() {
		nameStyle := s.Of(caption, s.Width(w), s.NoShrink(true), s.FontSize(13), s.When(edited, s.TextColor(blue)), wash)
		if multiline {
			nameStyle = s.Of(nameStyle, s.Margin(13, 0, 0, 0))
		}
		ui.Text(fieldName(k)).Style(nameStyle).Tooltip(k)
		placeholder := ""
		if k == "TRACKNUMBER" || k == "DISCNUMBER" {
			placeholder = "例如 1/12"
		}
		if k == "DATE" {
			placeholder = "YYYY-MM-DD"
		}
		if len(e.echo) > 0 && len(e.values(k)) == 0 {
			if v := fieldText(k, e.echo[0].Tags[k]); v != "" {
				placeholder = "曲库显示 · " + v
			}
		}
		if placeholder == "" {
			placeholder = "—"
		}
		inputStyle := s.Of(grow, s.Padding(7, 6), s.Height(34), s.FontSize(14.5), s.TextColor(ink), s.FontWeight(s.Regular),
			s.BorderWidth(0), s.Radius(5), s.Background(s.Transparent), s.Hover(s.Background(soft)),
			s.Focused(s.Background(soft), s.BorderWidth(0)), wash)
		if multiline {
			ui.TextArea(text).OnChange(change).Placeholder(placeholder).Label("编辑"+fieldName(k)).Style(inputStyle, s.Height(62), s.Margin(5, 0, 0, 0))
		} else {
			input := ui.TextInput(text).OnChange(change).Placeholder(placeholder).Label("编辑" + fieldName(k)).Style(inputStyle)
			if many(k) {
				input.Tooltip("多个值用中文分号「；」分隔，反斜线可转义")
			}
		}
		ui.Show(edited, func() {
			tool("rotate-ccw", "恢复 "+fieldName(k), func() {
				text.Set(fieldText(k, e.record.Tags[k]))
				a.set(e, k, e.record.Tags[k])
			}).Style(s.Width(22), s.Height(24), s.NoShrink(true), s.TextColor(blue), feedback)
		})
	})
}
func (a *App) fieldRow(e *editor, keys ...string) {
	ui.Row().Style(s.Gap(20), s.When(func() bool { return a.c.Size().Get().Width < 1280 }, s.Gap(12)), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		for _, k := range keys {
			a.field(e, k, len(keys) > 1)
		}
	})
}
func (a *App) basic(e *editor) {
	ui.ScrollView().Style(grow, s.Gap(0), s.Padding(4, 22, 18, 22), s.When(func() bool { return a.c.Size().Get().Width < 1280 }, s.Padding(4, 16, 18, 16))).Children(func() {
		a.fieldRow(e, "TITLE")
		a.fieldRow(e, "ARTIST")
		a.fieldRow(e, "ALBUM")
		a.fieldRow(e, "ALBUMARTIST")
		a.fieldRow(e, "TRACKNUMBER", "DISCNUMBER")
		a.fieldRow(e, "DATE", "GENRE")
		a.fieldRow(e, "COMPOSER", "LYRICIST")
		a.fieldRow(e, "COMMENT")
		a.quickTools(e)
	})
}
func (a *App) moreFields(e *editor) {
	add := ui.NewSignal(false)
	query := ui.NewSignal("")
	ui.Row().Style(s.Gap(10), s.NoShrink(true), s.Padding(16, 20, 0, 20)).Children(func() {
		ui.TextInput(query).Label("查找标签字段").Placeholder("查找字段或标签名").Style(grow, fieldStyle, s.Height(32), s.FontSize(13))
		action("plus", "自定义标签", ghost, func() { add.Set(true) }).Style(smallStyle, s.TextColor(blue))
	})
	ui.ScrollView().Style(grow, s.Gap(0), s.Padding(6, 21, 22, 21)).Children(func() {
		ui.DynamicOn(query.Get, func(q string) {
			q = strings.ToLower(strings.TrimSpace(q))
			fields := slices.Clone(extraFields)
			if q != "" {
				fields = append(slices.Clone(mainFields), fields...)
			}
			custom := e.allTags()
			for k := range e.patch.Tags {
				if _, ok := custom[k]; !ok {
					custom[k] = nil
				}
			}
			for _, k := range slices.Sorted(maps.Keys(custom)) {
				if !slices.Contains(mainFields, k) && !slices.Contains(extraFields, k) && !media.IsLyrics(k) {
					fields = append([]string{k}, fields...)
				}
			}
			fields = slices.DeleteFunc(fields, func(k string) bool { return !strings.Contains(strings.ToLower(k+" "+fieldName(k)), q) })
			if len(fields) == 0 {
				ui.Text("未找到相关字段").Style(caption)
			}
			for _, k := range fields {
				a.fieldRow(e, k)
			}
		})
	})
	ui.Dialog(add, func(panel ui.Element) {
		panel.Style(s.Width(420), s.Gap(14), s.Padding(23), enter)
		ui.Text("添加自定义标签").Style(title)
		name, value := ui.NewSignal(""), ui.NewSignal("")
		ui.TextInput(name).Placeholder("标签名，例如 CATALOGID").Label("标签名").Style(fieldStyle).Focus()
		ui.TextArea(value).Placeholder("标签值").Label("标签值").Style(fieldStyle, s.Height(90))
		action("plus", "添加到草稿", primary, func() {
			key := strings.ToUpper(strings.TrimSpace(name.Peek()))
			if len(e.values(key)) > 0 {
				a.c.Toast("该字段已存在，请直接编辑")
				return
			}
			p := media.Patch{Tags: media.Tags{key: fieldValues(key, value.Peek())}}
			if err := p.Validate(); err != nil {
				a.notice(err)
				return
			}
			if len(p.Tags[key]) == 0 {
				a.c.Toast("请输入标签值")
				return
			}
			a.apply(e, p)
			add.Set(false)
			if media.IsLyrics(key) {
				e.lyricKey.Set(key)
				a.tab.Set("lyrics")
			} else if slices.Contains(mainFields, key) {
				a.tab.Set("tags")
			}
		})
	})
}
func (a *App) artEditor(e *editor) {
	ui.ScrollView().Style(grow, s.Padding(22), s.Gap(18), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) {
			full := ui.NewSignal(b)
			ui.DynamicOn(full.Get, func(preview *ui.Bitmap) {
				albumImage(preview, 285, 5).Style(appear, s.Hover(s.Scale(1.015)), move).OnClick(func() { a.pickCover(e) }).Style(s.Cursor(s.CursorPointer)).Tooltip("选择本地封面")
			})
			text := "拖入图片或选择本地封面"
			if b != nil {
				data := e.art()
				text = "内嵌封面  ·  " + bytesLabel(int64(len(data)))
				ctx, cancel := context.WithCancel(a.ctx)
				ui.OnCleanup(cancel)
				go func() {
					if ctx.Err() != nil {
						return
					}
					large := decodeFor(ctx, data, 660)
					if large != nil && ctx.Err() == nil {
						a.c.Post(func() {
							if ctx.Err() == nil {
								full.Set(large)
							}
						})
					}
				}()
			}
			ui.Text(text).Style(label)
		})
		ui.Row().Style(s.Gap(9)).Children(func() {
			action("image", "选择图片", gentle, func() { a.pickCover(e) })
			action("download", "导出", button, func() { a.exportCover(e) }).Disabled(func() bool { return e.cover.Get() == nil })
			action("trash-2", "移除", ghost, func() { a.apply(e, media.Patch{ChangeCover: true}) }).Style(s.TextColor(danger)).Disabled(func() bool { return e.cover.Get() == nil })
		})
		ui.Text("JPG、PNG、WebP、GIF  ·  最大 20 MiB").Style(caption)
	})
}
