package uiapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

type echoAlbumPage struct {
	items   []echo.Album
	total   int
	message string
}

func (a *App) echoAlbums(current *ui.Signal[echo.Source], selected *ui.Signal[echo.Album], back func()) {
	term := ui.NewSignal("")
	page := ui.NewSignal(0)
	result := ui.NewSignal[*echoAlbumPage](nil)
	ui.Watch(current.Get, func(_, _ echo.Source) { page.Set(0) })
	type request struct {
		src  echo.Source
		term string
		page int
	}
	ui.Watch(func() request {
		return request{current.Get(), strings.TrimSpace(term.Get()), page.Get()}
	}, func(q, prev request) {
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		selected.Set(echo.Album{})
		result.Set(nil)
		go func() {
			if q.term != prev.term && q.term != "" {
				select {
				case <-ctx.Done():
					return
				case <-time.After(150 * time.Millisecond):
				}
			}
			p := &echoAlbumPage{}
			c, err := echo.Open(q.src)
			if err == nil {
				p.items, p.total, err = c.Albums(ctx, q.term, q.page)
				c.Close()
			}
			switch {
			case err != nil:
				p.message = err.Error()
			case len(p.items) == 0 && q.term != "":
				p.message = "没有匹配的专辑"
			case len(p.items) == 0:
				p.message = "此曲库暂无专辑"
			}
			a.c.Post(func() {
				if ctx.Err() == nil {
					result.Set(p)
				}
			})
		}()
	})

	ui.Row().Style(s.Gap(10)).Children(func() {
		action("arrow-left", "返回范围", ghost, back)
		ui.Row().Style(searchSurface, grow).Children(func() {
			icon("search", 16).Style(s.TextColor(muted))
			input := ui.TextInput(term).Placeholder("搜索专辑名或艺术家").OnChange(func() { page.Set(0) })
			input.Label("搜索 ECHO 专辑").Style(searchInput)
			ui.Shortcut(ui.Cmd, ui.KeyF, func() { focusSearch(input, term) })
			ui.Show(func() bool { return term.Get() != "" }, func() {
				tool("x", "清空专辑搜索", func() { term.Set(""); page.Set(0); input.Focus() }).KeepFocus().Style(s.Width(22), s.Height(26))
			})
		})
	})
	ui.Column().Style(border, s.Radius(9), s.Overflow(s.Clip), s.Height(350),
		s.When(func() bool { return a.c.Size().Get().Height < 760 }, s.Height(176))).Children(func() {
		ui.DynamicOn(result.Get, func(p *echoAlbumPage) {
			if p == nil {
				ui.Text("正在读取专辑…").Style(caption, s.Padding(15))
				return
			}
			if len(p.items) == 0 {
				ui.Text(p.message).Style(label, s.SingleLine(false), s.MaxLines(4), s.Padding(15)).Tooltip(p.message)
				return
			}
			echoAlbumList(p.items, selected)
		})
	})
	ui.Row().Style(s.Gap(5)).Children(func() {
		ui.Text(func() string {
			if x := selected.Get(); x.ID != "" {
				if x.Local == 0 {
					return "这张专辑没有可导入的本地歌曲"
				}
				return echoAlbumName(x)
			}
			return "选择专辑，可导入其中的本地歌曲"
		}).Style(caption, grow)
		ui.Text(func() string {
			if p := result.Get(); p != nil && p.total > 0 {
				return fmt.Sprintf("%s 张  ·  %d / %d", count(p.total), page.Get()+1, (p.total-1)/echo.AlbumPageSize+1)
			}
			return ""
		}).Style(caption, figures)
		tool("chevron-left", "上一页专辑", func() { page.Set(page.Peek() - 1) }).Disabled(func() bool { return page.Get() == 0 || result.Get() == nil })
		tool("chevron-right", "下一页专辑", func() { page.Set(page.Peek() + 1) }).Disabled(func() bool {
			p := result.Get()
			return p == nil || (page.Get()+1)*echo.AlbumPageSize >= p.total
		})
	})
}

func echoAlbumName(x echo.Album) string {
	return "专辑 · " + first(x.Title, "未命名专辑") + " · " + first(x.Artist, "未知艺术家")
}

func echoAlbumList(items []echo.Album, selected *ui.Signal[echo.Album]) {
	list := ui.List(items, func(x echo.Album) echo.Album { return x }, func(x echo.Album, row ui.ListRow) {
		title, artist := first(x.Title, "未命名专辑"), first(x.Artist, "未知艺术家")
		n := count(x.Tracks) + " 首"
		if x.Local != x.Tracks {
			n += " · 本地 " + count(x.Local) + " 首"
		}
		ui.Row().Style(s.Height(58), s.Gap(11), s.Padding(0, 14), rowline, s.Hover(s.Background(hover)), s.When(row.Selected, s.Background(tint))).Children(func() {
			icon("album", 18).Style(s.TextColor(muted), s.When(row.Selected, s.TextColor(blue)))
			ui.Column().Style(grow, s.Gap(3)).Children(func() {
				ui.Text(title).Style(subhead, s.FontSize(14), s.When(row.Selected, s.TextColor(blue))).Tooltip(title)
				ui.Text(artist).Style(caption).Tooltip(artist)
			})
			ui.Text(n).Style(caption, figures, s.NoShrink(true))
		}).Tooltip(first(x.ExamplePath, "没有可导入的本地歌曲"))
	})
	list.RowHeight(58).RowLabel(echoAlbumName).Select(selected).SelectionColor(tint).Style(grow).Label("ECHO 专辑列表")
}
