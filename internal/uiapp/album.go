package uiapp

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/organize"
)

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

func (a *App) albumSearch(w *organizer, panel ui.Element, empty *ui.Signal[bool]) {
	panel.Style(s.Width(904), s.Height(692))
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	p := &albumPicker{
		a: a, window: w, ctx: ctx, empty: empty,
		token: ui.NewSignal(""), busy: ui.NewSignal(false),
		info:     ui.NewSignal("可粘贴 MusicBrainz 或 Discogs 发行链接。搜索会把关键词或编号发给对应服务。"),
		selected: ui.NewSignal(-1), records: ui.NewSignalFunc([]match.Album(nil), nil),
		picture: ui.NewSignal[*albumPicture](nil), withArt: choice(a, &a.choices.AlbumArt),
	}
	p.searchControls()
	p.results()
	p.actions()
}

func (p *albumPicker) searchControls() {
	a, w := p.a, p.window
	term := ui.NewSignal(a.albumTerm(w.ids))
	source, country := choice(a, &a.choices.AlbumSource), choice(a, &a.choices.Region)
	field := ui.NewSignal(scopeChoice{"", "关键词"})
	search := func() {
		if p.busy.Peek() {
			return
		}
		q := strings.TrimSpace(term.Peek())
		if key := field.Peek().id; key != "" && !strings.Contains(q, "://") {
			q = key + ":" + q
		}
		src := match.AlbumProvider(source.Peek(), q)
		source.Set(src)
		p.lookup(src, q, country.Peek())
	}
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		tabStrip([]scopeChoice{{match.ITunes, "iTunes"}, {match.MusicBrainz, "MusicBrainz"}, {match.Discogs, "Discogs"}}, source.Get, func(v string) {
			if !p.busy.Peek() {
				p.reset()
				source.Set(v)
				field.Set(scopeChoice{"", "关键词"})
			}
		}, 108)
		ui.Spacer()
		ui.Show(func() bool { return source.Get() == match.ITunes }, func() {
			tabStrip([]scopeChoice{{"JP", "日本"}, {"CN", "中国"}, {"US", "美国"}, {"TW", "台湾"}, {"GB", "英国"}}, country.Get, func(v string) {
				if !p.busy.Peek() {
					p.reset()
					country.Set(v)
				}
			}, 55)
		})
	})
	ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
		ui.Button("").Label("检索方式").Style(button, s.Gap(5)).Disabled(p.busy.Get).Children(func() { ui.Text(func() string { return field.Get().name }); icon("chevron-down", 13) }).Menu(func(m *ui.Menu) {
			for _, k := range []scopeChoice{{"", "关键词"}, {"barcode", "条码"}, {"catno", "目录号"}, {"release", "发行编号"}} {
				m.Item(k.name).Checked(field.Peek() == k).OnClick(func() {
					p.reset()
					field.Set(k)
					if k.id != "" && source.Peek() == match.ITunes {
						source.Set(match.MusicBrainz)
					}
				})
			}
		})
		input := ui.TextInput(term).OnChange(p.reset).OnSubmit(search)
		ui.Shortcut(ui.Cmd, ui.KeyF, func() { focusSearch(input, term) })
		input.Label("搜索专辑名").Placeholder("专辑名、发行链接或编号").Style(fieldStyle, grow).Disabled(p.busy.Get)
		action("search", "搜索专辑", primary, search).Disabled(p.busy.Get)
		if e := a.current.Peek(); e != nil && slices.Contains(w.ids, e.record.ID) {
			ids := match.EditionOf(e.track().Tags)
			if !ids.Ambiguous && (ids.Release != "" || ids.Discogs != "") {
				action("refresh-cw", "按当前发行刷新", button, func() {
					if ids.Release != "" {
						source.Set(match.MusicBrainz)
						term.Set(ids.Release)
					} else {
						source.Set(match.Discogs)
						term.Set(ids.Discogs)
					}
					field.Set(scopeChoice{"release", "发行编号"})
					search()
				}).Disabled(p.busy.Get).Tooltip("使用当前曲目已有的发行 ID，核对差异后再暂存")
			}
		}
	})
	ui.Show(func() bool { return source.Get() == match.Discogs }, func() {
		ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			ui.TextInput(p.token).Password(true).Label("Discogs 个人令牌").Placeholder("Discogs 个人令牌").Style(fieldStyle, grow).Disabled(p.busy.Get)
			ui.Text("令牌仅在本窗口使用，查询发行编号也需要令牌。").Style(caption)
		})
	})
}

func (p *albumPicker) results() {
	ui.Row().Style(grow, s.Gap(16), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(grow, border, s.Radius(6), s.Overflow(s.Clip)).Children(func() {
			ui.Dynamic(func() {
				items := p.records.Get()
				if len(items) == 0 {
					ui.Column().Style(s.Padding(18), s.Gap(9)).Children(func() {
						ui.Text(keyText("选择专辑后可用 Alt+↑ / ↓ 切换版本")).Style(caption)
						ui.Text("手里有条码或厂牌目录号时，可在搜索框左侧切换检索方式。").Style(caption, s.SingleLine(false))
					})
					return
				}
				list := ui.List(items, func(x match.Album) string { return x.ID }, func(x match.Album, row ui.ListRow) {
					active := func() bool { return p.selected.Get() == row.Index() }
					ui.Column().Style(s.Height(79), s.Justify(s.Center), s.Padding(0, 14), s.Gap(5), rowline, s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), s.Cursor(s.CursorPointer)).OnClick(func() { p.choose(ui.Untrack(row.Index)) }).Children(func() {
						ui.Text(x.Title).Style(subhead, s.When(active, s.TextColor(blue))).Tooltip(x.Title)
						line := strings.TrimSpace(x.Artist + "  " + x.Date + "  " + x.Country)
						if x.Count > 0 {
							line += fmt.Sprintf("  ·  %d 首", x.Count)
						}
						ui.Text(line).Style(caption).Tooltip(line)
						detail := x.Source + "  " + strings.TrimSpace(x.Label+"  "+x.Catalog+"  "+x.Medium+"  "+x.Barcode+"  "+x.Note)
						ui.Text(detail).Style(caption, s.FontSize(12)).Tooltip(detail + "  " + x.ID)
					})
				}).RowHeight(79)
				list.Style(grow).Label("专辑候选").Tooltip(keyText("Alt+↑ / ↓ 切换专辑"))
				candidateKeys(len(items), p.selected.Peek, func(i int) {
					p.choose(i)
					list.ScrollTo(i, 0)
				})
			})
		})
		ui.Column().Style(s.Width(207), s.Gap(11), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(p.picture.Get, func(pic *albumPicture) {
				var thumb *ui.Bitmap
				if pic != nil {
					thumb = pic.thumb
				}
				albumImage(thumb, 182, 7)
			})
			ui.Text(p.info.Get).Style(caption, s.Width(s.Percent(100)), s.SingleLine(false), s.MaxLines(4), s.LineHeight(1.5)).Tooltip(p.info.Get)
			ui.Show(p.busy.Get, func() { ui.Spinner() })
		})
	})
}

func (p *albumPicker) actions() {
	ui.Row().Style(s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Checkbox(p.empty, "只填入空字段").Disabled(p.busy.Get)
		ui.Show(func() bool { pic := p.picture.Get(); return pic != nil && pic.thumb == nil }, func() {
			ui.Text("未取得封面，仅配对曲目").Style(caption)
		}, func() {
			ui.Checkbox(p.withArt, "同时导入封面").Disabled(p.busy.Get).Tooltip("等待封面加载后再配对。取消勾选可直接配对曲目。")
		})
		ui.Spacer()
		action("image", "比对与多图", button, func() {
			album := ui.Untrack(p.selection)
			if album == nil {
				return
			}
			art := &artPicker{album: *album}
			if album.Source == match.Discogs {
				art.token = p.token.Peek()
			}
			p.a.organizer.Set(&organizer{mode: releaseArtMode, ids: p.window.ids, empty: p.empty.Peek(), art: art})
		}).Disabled(func() bool { return p.selection() == nil }).Tooltip("比较原图，选择高清封面、封底、册页或碟面")
		action("image", "只取封面", button, func() {
			album, pic := ui.Untrack(p.selection), p.picture.Peek()
			if album == nil || pic == nil || pic.thumb == nil {
				return
			}
			o := planOptions{mode: albumCoverMode, ids: p.window.ids, empty: p.empty.Peek(), cover: pic.data, edition: album.Edition()}
			p.a.organizer.Set(nil)
			p.a.preparePlan(o)
		}).Disabled(func() bool {
			pic := p.picture.Get()
			return p.selection() == nil || pic == nil || pic.thumb == nil
		})
		dialogAction("album", "整专配对", p.pair, p.pairDisabled)
	})
}
