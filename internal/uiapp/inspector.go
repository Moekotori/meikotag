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

func embeddedLabel(keys string) string {
	list := strings.Fields(keys)
	for i, k := range list {
		list[i] = fieldName(k)
	}
	return strings.Join(list, "、")
}

func (a *App) inspector(shown *ui.Signal[*editor]) {
	ui.Column().Style(s.NoShrink(true), s.Width(func() s.Length {
		w := a.c.Size().Get().Width
		return s.Px(max(399, min(680, w*.357)))
	}), s.BorderWidth(0, 0, 0, 1), s.BorderColor(line), a.wallFill(wallSidebar, paper), a.wallBorder()).Children(func() {
		ui.DynamicOn(shown.Get, func(e *editor) {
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
							ui.Show(func() bool { return a.ids.Get().Len() != 0 }, func() {
								icon("tags", 34).Style(s.TextColor(muted))
								ui.Text("选择歌曲来编辑标签").Style(label)
							})
						})
					})
				})
				return
			}
			stale := func() bool { return a.current.Get() != e }
			ui.Column().Style(grow).AccessHidden(stale).IgnoreInput(func() bool { return stale() || a.writing.Get() }).Children(func() {
				a.trackHero(e)
				ui.DynamicOn(func() bool { e.version.Get(); return len(e.echo) > 0 }, func(bool) { a.tabs(e) })
				review := ui.NewSignal(false)
				a.firstEditHint(e)
				previous := tabIndex(a.tab.Peek())
				ui.DynamicOn(func() string { return a.tab.Get() + "#" + strconv.Itoa(e.version.Get()) }, func(_ string) {
					next := tabIndex(a.tab.Peek())
					motion := pageMotion(previous, next)
					previous = next
					ui.Column().Style(grow, motion).Children(func() {
						switch a.tab.Peek() {
						case "lyrics":
							a.lyricEditor(e)
						case "preview":
							a.previewLyrics(e)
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
				a.editorActions(e, review)
			})
		})
	})
}
func (a *App) trackHero(e *editor) {
	r := e.record
	short := func() bool { return a.c.Size().Get().Height < 750 }
	small := func() bool { return short() || a.c.Size().Get().Width < 1280 }
	ui.Row().Style(s.NoShrink(true), s.Padding(19, 21, 11, 21), s.Gap(19), s.When(small, s.Padding(11, 15, 6, 15), s.Gap(13))).Children(func() {
		ui.DynamicOn(small, func(compact bool) {
			side := float32(111)
			if compact {
				side = 89
			}
			a.jacket(e, side)
		})
		ui.Column().Style(grow, s.Gap(5), s.When(small, s.Gap(3))).Children(func() {
			ui.Text(func() string {
				e.fields.Get()
				name := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
				if len(e.echo) != 0 {
					name = first(e.echo[0].Tags.First("TITLE"), name)
				}
				return first(firstValue(e.values("TITLE")), name)
			}).Style(title, s.FontSize(23), s.LetterSpacing(-.3), s.When(small, s.FontSize(19))).Tooltip(r.Path)
			artist := func() string {
				e.fields.Get()
				return byline(strings.Join(e.values("ARTIST"), " / "), firstValue(e.values("ALBUM")))
			}
			ui.Text(artist).Style(label, s.FontSize(14), s.When(small, s.FontSize(13))).Tooltip(artist)
			info := []string{r.Format}
			if v := quality(r.Summary); v != "" {
				info = append(info, v)
			} else if r.Kbps > 0 {
				info = append(info, fmt.Sprintf("%d kbps", r.Kbps))
			}
			if r.Millis > 0 {
				info = append(info, timeCode(r.Millis))
			}
			info = append(info, bytesLabel(r.Size))
			ui.Text(strings.Join(info, "  ·  ")).Style(caption, figures, s.FontSize(12), s.Cursor(s.CursorPointer)).
				Tooltip("查看文件信息").OnClick(func() { a.tab.Set("file") })
			ui.Row().Style(s.Gap(3), s.Margin(3, 0, 0, 0), s.When(small, s.Margin(1, 0, 0, 0))).Children(func() {
				ui.Row().Style(s.Radius(5), border, s.NoShrink(true),
					s.When(func() bool { return !a.advanced() }, s.Background(tint), s.BorderColor(tint))).Children(func() {
					ui.Button("").Label("联网补全").Tooltip(keyText("联网补全  ·  Ctrl+M")).OnClick(a.matchCurrentTab).Style(ghost, s.Padding(0, 9), s.Gap(6), s.Height(29)).Children(func() {
						icon("cloud-download", 16)
						ui.Text(func() string {
							if e.lyricsOnly {
								return "补全歌词"
							}
							switch a.tab.Get() {
							case "lyrics", "preview":
								return "补全歌词"
							case "cover":
								return "补全封面"
							}
							return "联网补全"
						}).Style(s.NoWrap(true))
					})
					if e.lyricsOnly {
						return
					}
					ui.Show(a.advanced, func() {
						vline(15)
						tool("chevron-down", "选择补全范围", nil).Style(s.Width(28), s.Height(29)).Menu(func(m *ui.Menu) {
							for _, opt := range scopes {
								m.Item(opt.name).OnClick(func() { a.startMatch(opt.id) })
							}
						})
					})
				})
				ui.Spacer()
				ui.Show(a.advanced, func() {
					tool("image", "选择封面", func() { a.pickCover(e) })
					tool("refresh-cw", "重新读取  ·  F5", a.reload)
				})
				tool("ellipsis", "文件操作", nil).Menu(func(m *ui.Menu) {
					m.Item("在文件夹中显示").Shortcut(ui.Cmd|ui.Shift, ui.KeyE).OnClick(a.reveal)
					m.Item("重新读取文件").Shortcut(0, ui.KeyF5).OnClick(a.reload)
					m.Item("恢复上次保存前的文件").Disabled(e.receipt.Backup == "" || !e.patch.Empty()).OnClick(func() {
						a.confirmRestore(r.ID, e.receipt)
					})
					m.Separator()
					m.Item("查看技术信息").OnClick(func() { a.tab.Set("file") })
					m.Item("从曲库移除").Danger().OnClick(func() { a.remove([]int64{r.ID}) })
				})
			})
		})
	})
	if e.lyricsOnly {
		ui.Row().Style(s.Padding(0, 20), s.Gap(8), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Text("音游歌曲 · 仅支持歌词补全").Style(caption, s.TextColor(blue))
			action("", "重新隐藏", ghost, func() {
				a.rhythmID = 0
				a.clearChecks()
				a.refresh(0, false)
			}).Style(smallStyle)
		})
	}
	if r.ExternalTags() {
		ui.Text("写入同名 .meikotag 独立标签，原文件保持不变").Style(caption, s.TextColor(blue), s.Padding(0, 20)).Tooltip(media.TagPath(r.Path))
	} else if keys := r.EmbeddedFields(); keys != "" {
		ui.Text(func() string {
			e.fields.Get()
			e.version.Get()
			if e.record.UsesCompanion(e.patch) {
				return "本次修改将一起保存到同名 .meikotag"
			}
			return "优先写入原文件，字段或空间不足时保存独立标签"
		}).Style(caption, s.TextColor(blue), s.Padding(0, 20)).Tooltip("可写入文件的标签 · " + embeddedLabel(keys))
	}
	if e.stale {
		ui.Row().Style(s.Gap(8), s.Padding(0, 20), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Text("文件已在外部更改").Style(caption, s.TextColor(danger))
			action("", "核对草稿", gentle, func() { a.conflict.Set(e) }).Style(smallStyle)
		})
	}
	if e.record.Tags.ConflictingMetadata() {
		ui.Show(func() bool { e.fields.Get(); return e.allTags().ConflictingMetadata() }, func() {
			action("circle-alert", "标签值冲突 · 前往扩展页选择保留值", ghost, func() {
				a.mode.Set(advancedMode)
				a.tab.Set("extra")
			}).Style(smallStyle, s.TextColor(amber), s.Padding(0, 20))
		})
	}
}

// The same record as on the opening screen slides a little way out of
// the sleeve. Keep the drawing still while editing and during playback.
func (a *App) jacket(e *editor, side float32) {
	over := ui.NewSignal(false)
	frame := ui.Box().Style(s.Width(side*1.16), s.Height(side), s.Cursor(s.CursorPointer), s.NoShrink(true)).
		Role(ui.RoleButton).Focusable().Label("查看封面").Tooltip("查看或更换封面").
		OnHover(over.Set).OnClick(func() { a.tab.Set("cover") })
	hot := func() bool { return over.Get() || frame.Focused() }
	frame.Children(func() {
		ui.Show(func() bool { return e.cover.Get() != nil }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(side*.03), s.Left(side*.20), s.Width(side*.94), s.Height(side*.94), s.When(hot, s.X(side*.10)), glide).Draw(drawRecord)
		})
		ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) {
			albumImage(b, side, 5).Style(s.Shadow(s.BoxShadow{Y: 3, Blur: 10, Color: s.Hex("#10274722")}), s.When(hot, s.X(-2)), glide)
		})
	})
}
func firstValue(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

var editorTabs = []scopeChoice{{"tags", "标签"}, {"extra", "扩展"}, {"lyrics", "歌词"}, {"cover", "封面"}, {"file", "文件"}, {"echo", "ECHO"}}
var simpleTabs = slices.Concat(editorTabs[:1], editorTabs[2:])

func tabIndex(id string) int {
	if id == "preview" {
		id = "lyrics"
	}
	for i, tab := range editorTabs {
		if id == tab.id {
			return i
		}
	}
	return 0
}

func (a *App) tabs(e *editor) {
	ui.Row().Style(rowline, s.Padding(0, 9), s.NoShrink(true)).Children(func() {
		active := func() string {
			v := a.tab.Get()
			if v == "preview" {
				return "lyrics"
			}
			if v == "echo" && len(e.echo) == 0 {
				return "tags"
			}
			return v
		}
		ui.DynamicOn(a.advanced, func(advanced bool) {
			items := simpleTabs
			if advanced {
				items = editorTabs
			}
			if len(e.echo) == 0 {
				items = items[:len(items)-1]
			}
			editorTabStrip(items, active, a.tab.Set, 62)
		})
	})
}
func (a *App) editorActions(e *editor, review *ui.Signal[bool]) {
	dirty := func() bool { return a.dirty.Has(e.record.ID) }
	clean := func() bool { return !dirty() }
	showReview := func() {
		if a.current.Peek() == e && a.dirty.PeekHas(e.record.ID) {
			review.Set(true)
		}
	}
	ui.Shortcut(ui.Cmd, ui.KeyD, func() {
		if a.submitCell != nil {
			a.submitCell(showReview)
		} else {
			showReview()
		}
	})
	changes := ui.NewMemo(func() int {
		e.fields.Get()
		n := len(e.patch.Tags)
		if e.patch.ChangeCover {
			n++
		}
		return n
	})
	// Typing and erasing the first edit toggles this bar often. Keep
	// its small controls mounted, out of layout and focus when hidden.
	narrow := func() bool { return a.c.Size().Get().Width < 1260 }
	ui.Row().Style(before, s.Height(69), a.wallFill(wallPanel, soft), a.wallBorder(), s.Padding(0, 18), s.NoShrink(true), s.Gap(8),
		s.When(narrow, s.Padding(0, 12), s.Gap(4))).Children(func() {
		ui.Button("").Label("打开所在位置").Tooltip(e.record.Path+"\n在文件夹中显示").OnClick(a.reveal).
			Style(ghost, s.MinWidth(28), s.Height(34), s.Padding(0, 5), s.Gap(7), s.Justify(s.Start), s.TextColor(muted), s.When(clean, s.Grow(1))).Children(func() {
			icon("folder-open", 16)
			ui.Text(filepath.Base(e.record.Path)).Hidden(dirty).Style(grow, s.SingleLine(true), s.FontSize(12.5))
		})
		ui.Column().Hidden(clean).Style(s.Gap(1)).Children(func() {
			ui.Button("").Label("查看更改").Tooltip(keyText("查看更改  ·  Ctrl+D")).Style(ghost, s.TextColor(blue), s.Height(31), s.Padding(0, 6), s.Gap(5), feedback).OnClick(showReview).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d 项未保存", changes.Get()) }).Style(figures)
				icon("chevron-right", 15)
			})
			ui.Text("备份已关闭").Hidden(a.backup).Style(caption, s.TextColor(amber), s.Padding(0, 6))
		})
		ui.Spacer().Hidden(clean)
		action("rotate-ccw", "放弃修改", ghost, a.reload).Hidden(clean).Style(smallStyle, s.Height(34)).Tooltip("放弃当前歌曲的草稿并重新读取")
		ui.Text("备份已关闭").Hidden(func() bool { return a.backup.Get() || dirty() }).Style(caption, s.TextColor(amber), s.NoShrink(true))
		ui.Button("").Label("保存当前歌曲").OnClick(a.save).Style(primary, s.Height(37), s.Padding(0, 14), s.NoShrink(true),
			s.When(narrow, s.Padding(0, 10))).Disabled(func() bool { return !dirty() || e.stale || a.scanning.Get() || a.writing.Get() }).Tooltip(func() string {
			if e.stale {
				return "文件已更改，请先重新读取"
			}
			if !a.backup.Get() {
				return keyText("直接写入文件，不保留备份  ·  Ctrl+S")
			}
			return keyText("写入文件并保留上一版备份  ·  Ctrl+S")
		}).Children(func() {
			icon("save", 16)
			ui.Text("保存当前歌曲").Style(s.NoWrap(true))
			ui.Text(keyText("Ctrl+S")).Hidden(narrow).Style(s.FontSize(11), s.Opacity(.8))
		})
	})
	ui.Dialog(review, func(panel ui.Element) { a.reviewDraft(e, panel, func() { review.Set(false) }) })
}
func (a *App) field(e *editor, k string, paired bool) {
	text := ui.NewSignal(fieldText(k, e.values(k)))
	// A keystroke changes one field. Leave the other rows' layout, border
	// and restore controls alone until their own draft state changes.
	edited := ui.NewMemo(func() bool {
		e.fields.Get()
		_, ok := e.patch.Tags[k]
		return ok
	}).Get
	change := func() {
		values := fieldValues(k, text.Peek())
		if len(e.record.Tags[k]) > 1 && !media.IsLyrics(k) {
			values = echo.Split(text.Peek())
		}
		a.set(e, k, values)
	}

	// The value and its label stay aligned when the restore button appears.
	multiline := k == "COMMENT" || strings.Contains(text.Peek(), "\n")
	w := float32(78)
	if !slices.Contains(mainFields, k) {
		w = 117
	}
	short := func() bool { return a.c.Size().Get().Height < 745 }
	rowStyle := s.Of(grow, s.Height(47), s.Gap(6), s.When(short, s.Height(42)))
	if multiline {
		rowStyle = s.Of(rowStyle, s.Height(82), s.Align(s.Start), s.When(short, s.Height(68)))
	}
	ui.Row().Style(rowStyle).Children(func() {
		var input ui.Element
		nameStyle := s.Of(caption, s.Width(w), s.NoShrink(true), s.FontSize(13), s.Cursor(s.CursorText), s.When(edited, s.TextColor(blue), s.FontWeight(s.Medium)), wash)
		if paired {
			nameStyle = s.Of(nameStyle, s.When(func() bool { return a.c.Size().Get().Width < 1360 }, s.Width(54)))
		}
		if multiline {
			nameStyle = s.Of(nameStyle, s.Margin(14, 0, 0, 0))
		}
		help := k
		if many(k) {
			help += "\n多个值用中文分号「；」分隔，反斜线可转义"
		}
		ui.Text(fieldName(k)).Style(nameStyle).Tooltip(help).OnClick(func() { input.Focus() })
		placeholder := ""
		switch k {
		case "TITLE":
			placeholder = "填写歌名"
		case "ARTIST":
			placeholder = "歌手或乐队"
		case "ALBUM":
			placeholder = "填写专辑名"
		case "TRACKNUMBER", "DISCNUMBER":
			placeholder = "例如 1/12"
		case "DATE":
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
		inputStyle := s.Of(grow, s.Padding(7, 6), s.Height(35), s.FontSize(14.5), s.TextColor(ink), s.FontWeight(s.Regular),
			s.BorderWidth(0, 0, 1, 0), s.Radius(0), s.BorderColor(line), s.Background(func() s.Color {
				if surface := a.appearance.wall.surface.Get(); surface.active {
					return paper.Alpha(surface.alpha[wallPanel])
				}
				return s.Transparent
			}),
			a.rowFill(edited, tint.Alpha(.54), cobalt.Alpha(.16)), s.When(edited, s.BorderColor(blue.Alpha(.56)), s.Padding(7, 31, 7, 6)),
			s.Hover(s.Background(mist), s.BorderColor(edge)), s.Focused(s.Background(paper), s.BorderColor(blue)), wash)
		if multiline {
			ui.TextArea(text).OnChange(change).Placeholder(placeholder).Label("编辑"+fieldName(k)).Style(inputStyle, s.Height(68), s.Margin(6, 0, 0, 0), s.When(short, s.Height(56))).Ref(&input)
		} else {
			ui.TextInput(text).OnChange(change).Placeholder(placeholder).Label("编辑" + fieldName(k)).Style(inputStyle).Ref(&input)
		}
		ui.Show(edited, func() {
			reset := tool("rotate-ccw", "恢复 "+fieldName(k), func() {
				text.Set(fieldText(k, e.record.Tags[k]))
				a.set(e, k, e.record.Tags[k])
				a.afterRestore(e.record.ID)
				input.Focus()
			}).Style(s.Position(s.Absolute), s.Right(3), s.Top(10), s.Width(26), s.Height(27), s.TextColor(blue), s.When(short, s.Top(8)), feedback)
			reset.Tooltip("还原为 " + first(previewLine(fieldText(k, e.record.Tags[k])), "空白"))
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
	ui.ScrollView().Style(grow, s.Gap(0), s.Padding(13, 22, 18, 22),
		s.When(func() bool { return a.c.Size().Get().Width < 1280 }, s.Padding(8, 16, 18, 16)),
		s.When(a.shortEditor, s.Padding(4, 16, 5, 16))).Children(func() {
		a.fieldRow(e, "TITLE")
		a.fieldRow(e, "ARTIST")
		a.fieldRow(e, "ALBUM")
		ui.Show(a.advanced, func() {
			a.fieldRow(e, "ALBUMARTIST")
			ui.Show(func() bool { e.version.Get(); return e.record.Tags.CreditChange(e.patch.Tags) != "" }, func() {
				ui.Text(func() string { e.version.Get(); return e.record.Tags.CreditChange(e.patch.Tags) }).Style(caption, s.TextColor(amber), s.MaxLines(2))
			})
			ui.Box().Style(s.Height(12), s.NoShrink(true))
			a.fieldRow(e, "TRACKNUMBER", "DISCNUMBER")
			a.fieldRow(e, "DATE", "GENRE")
			a.fieldRow(e, "COMPOSER", "LYRICIST")
			a.fieldRow(e, "COMMENT")
			a.quickTools(e)
		}, func() { a.simpleTools(e) })
	})
}
func (a *App) moreFields(e *editor) {
	add := ui.NewSignal(false)
	query := ui.NewSignal("")
	ui.Row().Style(s.Gap(10), s.NoShrink(true), s.Padding(16, 20, 0, 20)).Children(func() {
		ui.TextInput(query).Label("查找标签字段").Placeholder("查找字段或标签名").Style(grow, fieldStyle, s.Height(32), s.FontSize(13))
		tool("tags", keyText("物理标签 · Ctrl+Alt+I"), a.currentPhysical)
		action("plus", "自定义标签", ghost, func() { add.Set(true) }).Style(smallStyle, s.TextColor(blue))
	})
	ui.ScrollView().Style(grow, s.Gap(0), s.Padding(6, 21, 22, 21)).Children(func() {
		for _, key := range []string{"MUSICBRAINZ_TRACKID", "MUSICBRAINZ_ALBUMID", "MUSICBRAINZ_RELEASETRACKID", "MUSICBRAINZ_RELEASEGROUPID", "TRACKNUMBER", "TRACKTOTAL", "DISCNUMBER", "DISCTOTAL", "ORIGINALDATE", "RELEASESTATUS", "COMPILATION", "RELEASECOUNTRY", "DISCOGS_RELEASE_ID", "MOVEMENT", "MOVEMENTNUMBER", "MOVEMENTTOTAL", "SHOWMOVEMENT"} {
			if !e.record.Tags.ConflictingValue(key) {
				continue
			}
			ui.Show(func() bool { e.fields.Get(); return media.Tags{key: e.values(key)}.ConflictingValue(key) }, func() {
				action("circle-alert", fieldName(key)+" · 选择保留值", gentle, nil).Style(smallStyle, s.TextColor(amber)).Menu(func(m *ui.Menu) {
					for _, id := range e.values(key) {
						m.Item(id).OnClick(func() { a.apply(e, media.Patch{Tags: media.Tags{key: {id}}}) })
					}
				})
			})
		}
		ui.DynamicOn(query.Get, func(q string) {
			q = strings.ToLower(strings.TrimSpace(q))
			fields := slices.Clone(extraFields)
			credits := []string{"ARTIST", "ARTISTS", "MUSICBRAINZ_ARTISTID", "ALBUMARTIST", "ALBUMARTISTS", "MUSICBRAINZ_ALBUMARTISTID"}
			if q != "" {
				fields = append(slices.Clone(mainFields), fields...)
				for _, k := range classicalFields {
					if !slices.Contains(fields, k) {
						fields = append(fields, k)
					}
				}
			}
			custom := e.allTags()
			for k := range e.patch.Tags {
				if _, ok := custom[k]; !ok {
					custom[k] = nil
				}
			}
			for _, k := range slices.Sorted(maps.Keys(custom)) {
				if !slices.Contains(mainFields, k) && !slices.Contains(credits, k) && !slices.Contains(extraFields, k) && !(q != "" && slices.Contains(classicalFields, k)) && !media.IsLyrics(k) {
					fields = append([]string{k}, fields...)
				}
			}
			fields = slices.DeleteFunc(fields, func(k string) bool { return slices.Contains(credits, k) })
			fields = append(credits, fields...)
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
func (a *App) embedFolderCover(e *editor) {
	if e.externalArt() {
		a.apply(e, media.Patch{ChangeCover: true, Cover: e.external.Data})
	}
}

func (a *App) artEditor(e *editor) {
	short := func() bool { return a.c.Size().Get().Height < 840 }
	// Scale the existing bitmap, not the source artwork. Keep both action
	// rows within reach without restarting the decode on each resize.
	side := func() float32 { return min(285, max(124, a.c.Size().Get().Height-450)) }
	ui.ScrollView().Style(grow, s.Padding(22), s.Gap(18), s.Align(s.Center),
		s.When(short, s.Padding(10), s.Gap(8))).Children(func() {
		ui.DynamicOn(e.cover.Get, func(b *ui.Bitmap) {
			full := ui.NewSignal(b)
			ui.DynamicOn(full.Get, func(preview *ui.Bitmap) {
				ui.DynamicOn(side, func(size float32) {
					albumImage(preview, size, 5).Style(s.Hover(s.Scale(1.015)), move).OnClick(func() { a.pickCover(e) }).Style(s.Cursor(s.CursorPointer)).Tooltip("选择本地封面")
				})
			})
			text := "拖入图片或选择本地封面"
			if b != nil {
				data := e.art()
				text = "主封面  ·  " + bytesLabel(int64(len(data)))
				if e.externalArt() {
					data = e.external.Data
					text = "目录预览  ·  " + filepath.Base(e.external.Path) + "  ·  未导入"
				}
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
			ui.Show(func() bool { e.cover.Get(); return e.externalArt() }, func() {
				action("image", folderMode, primary, func() { a.embedFolderCover(e) }).Tooltip(e.external.Path)
			}, func() {
				action("download", "导出", button, func() { a.exportCover(e) }).Disabled(func() bool { return e.cover.Get() == nil })
				busy := ui.NewSignal(false)
				action("trash-2", "移除", ghost, func() { a.removeMainPicture(e, busy) }).Style(s.TextColor(danger)).Tooltip("移除当前主图，保存前可撤销").Disabled(func() bool { return busy.Get() || e.cover.Get() == nil || a.writing.Get() || e.stale })
			})
		})
		ui.Row().Style(s.Gap(9)).Children(func() {
			action("sliders-horizontal", "调整图片", button, func() { a.singleArt(e) })
			if e.record.CanManagePictures() {
				action("image", "管理多图", gentle, func() { a.work.pictures.Set(e) })
			}
		})
		ui.Text("JPG、PNG、WebP、GIF  ·  最大 20 MiB").Style(caption)
	})
}
