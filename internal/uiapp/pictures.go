package uiapp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

var pictureKinds = []string{"其他", "文件图标", "其他图标", "封面", "封底", "册页", "碟面", "主唱 / 主演", "艺术家", "指挥", "乐队 / 乐团", "作曲", "作词", "录音地点", "录音现场", "演出现场", "视频截图", "亮色鱼", "插画", "艺术家标志", "厂牌标志"}

func gallerySummary(pics media.PictureList) string {
	if len(pics) == 0 {
		return "移除全部内嵌图片"
	}
	names := make([]string, 0, len(pics))
	for _, p := range pics {
		names = append(names, pictureKinds[p.Kind])
	}
	return fmt.Sprintf("共 %d 张 · %s", len(pics), strings.Join(names, "、"))
}

// A front and back can have identical image bytes. Load the ordered
// gallery only when removing a main picture, so that the next visible
// image and the complete remaining list can both be verified on save.
func (a *App) removeMainPicture(e *editor, busy *ui.Signal[bool]) {
	if busy.Peek() || a.current.Peek() != e || a.writing.Peek() || e.stale {
		return
	}
	remove := func(list media.PictureList) {
		next := list.ReplaceMain(nil)
		patch := next.Patch()
		patch.PictureBase = list.Origin()
		a.apply(e, patch)
		if len(next) > 0 {
			a.c.Toast(fmt.Sprintf(keyText("已暂存移除主图，保留其余 %d 张图片。Ctrl+Z 可撤销"), len(next)))
		}
	}
	if e.patch.Pictures != nil {
		remove(e.patch.Pictures)
		return
	}
	record := e.record
	if !record.HasCover || !record.CanManagePictures() {
		a.apply(e, media.Patch{ChangeCover: true})
		return
	}
	busy.Set(true)
	version := e.fields.Peek()
	go func() {
		ps, err := media.ReadPictures(a.ctx, record)
		if a.ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			busy.Set(false)
			if a.current.Peek() != e || version != e.fields.Peek() || a.writing.Peek() || e.stale {
				return
			}
			if err != nil {
				a.notice(err)
				return
			}
			remove(ps)
		})
	}()
}

type pictureRow struct {
	original media.Picture
	kind     *ui.Signal[byte]
	desc     *ui.Signal[string]
	thumb    *ui.Signal[*ui.Bitmap]
}
type pictureEditor struct {
	a       *App
	ctx     context.Context
	rows    []*pictureRow
	chosen  *ui.Signal[*pictureRow]
	rev     *ui.Signal[int]
	busy    *ui.Signal[bool]
	disk    media.PictureList
	preview chan struct{}
}

func (g *pictureEditor) row(p media.Picture) *pictureRow {
	x := &pictureRow{p, ui.NewSignal(p.Kind), ui.NewSignal(p.Description), ui.NewSignal[*ui.Bitmap](nil)}
	go func() {
		select {
		case g.preview <- struct{}{}:
		case <-g.ctx.Done():
			return
		}
		b := decodeFor(g.ctx, p.Data, 102)
		<-g.preview
		if g.ctx.Err() == nil {
			g.a.c.Post(func() {
				if g.ctx.Err() == nil {
					x.thumb.Set(b)
				}
			})
		}
	}()
	return x
}
func (g *pictureEditor) list() media.PictureList {
	out := make(media.PictureList, len(g.rows))
	for i, x := range g.rows {
		out[i] = x.original
		out[i].Kind = x.kind.Peek()
		out[i].Description = x.desc.Peek()
	}
	return out
}
func (g *pictureEditor) load(ps media.PictureList) {
	g.rows = nil
	for _, p := range ps {
		g.rows = append(g.rows, g.row(p))
	}
	g.selectIndex(ps.MainIndex())
}
func (g *pictureEditor) selectIndex(i int) {
	if len(g.rows) == 0 {
		g.chosen.Set(nil)
	} else {
		g.chosen.Set(g.rows[min(max(0, i), len(g.rows)-1)])
	}
	g.rev.Update(inc)
}

func (g *pictureEditor) importFiles(paths []string, replace *pictureRow) {
	if g.busy.Peek() || len(paths) == 0 {
		return
	}
	if replace == nil && len(paths)+len(g.rows) > media.MaxPictures {
		g.a.c.Toast("每首最多管理 32 张图片")
		return
	}
	left := media.MaxPictureBytes
	for _, row := range g.rows {
		if row != replace {
			left -= len(row.original.Data)
		}
	}
	g.busy.Set(true)
	go func() {
		var images [][]byte
		var err error
		for _, path := range paths {
			if g.ctx.Err() != nil {
				return
			}
			var data []byte
			data, err = media.LoadCover(path)
			if err != nil {
				break
			}
			left -= len(data)
			if left < 0 {
				err = fmt.Errorf("图片总量超过 32 MiB，请先缩小图片")
				break
			}
			images = append(images, data)
		}
		g.a.c.Post(func() {
			if g.ctx.Err() != nil {
				return
			}
			g.busy.Set(false)
			if err != nil {
				g.a.notice(err)
				return
			}
			if replace != nil {
				if idx := slices.Index(g.rows, replace); idx >= 0 {
					g.rows[idx] = g.row(media.Picture{Kind: replace.kind.Peek(), Description: replace.desc.Peek(), Data: images[0]})
					g.selectIndex(idx)
				}
				return
			}
			used := map[byte]bool{}
			for _, r := range g.rows {
				used[r.kind.Peek()] = true
			}
			index := len(g.rows)
			for _, data := range images {
				kind := byte(5)
				for _, k := range []byte{3, 4, 6} {
					if !used[k] {
						kind = k
						break
					}
				}
				used[kind] = true
				g.rows = append(g.rows, g.row(media.Picture{Kind: kind, Data: data}))
			}
			g.selectIndex(index)
		})
	}()
}
func (g *pictureEditor) pick(replace *pictureRow) {
	path := g.a.chooseFile("选择图片", []string{"jpg", "jpeg", "png", "webp", "gif"})
	if path != "" {
		g.importFiles([]string{path}, replace)
	}
}
func (g *pictureEditor) setKind(x *pictureRow, k byte) {
	// Promoting a new front swaps its former role with the current front.
	if k == 3 && x.kind.Peek() != 3 {
		for _, r := range g.rows {
			if r.kind.Peek() == 3 {
				r.kind.Set(x.kind.Peek())
				break
			}
		}
	}
	x.kind.Set(k)
	g.rev.Update(inc)
}
func (g *pictureEditor) menu(x *pictureRow, m *ui.Menu) {
	choices := func(m *ui.Menu, kinds []byte) {
		for _, k := range kinds {
			m.Item(pictureKinds[k]).Radio(k == x.kind.Peek()).OnClick(func() { g.setKind(x, k) })
		}
	}
	choices(m, []byte{3, 4, 5, 6, 18, 20, 0})
	m.Submenu("人物与现场", func(m *ui.Menu) { choices(m, []byte{7, 8, 9, 10, 11, 12, 13, 14, 15, 16}) })
	m.Submenu("更多类型", func(m *ui.Menu) { choices(m, []byte{1, 2, 17, 19}) })
}

func (a *App) picturesDialog(e *editor, panel ui.Element) {
	close := func() { a.work.pictures.Set(nil) }
	panel.Style(s.Width(818), s.MaxWidth(s.Percent(95)), s.Height(610), s.MaxHeight(s.Percent(93)), s.Padding(22), s.Gap(12), s.Radius(14), enter)
	dialogTitle("image", "管理多图", close)
	ui.Text(e.record.DisplayTitle()+"   ·   拖入图片可一次添加多张，封面优先作为主图。").Style(caption, s.MaxLines(1))
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	g := &pictureEditor{a: a, ctx: ctx, chosen: ui.NewSignal[*pictureRow](nil), rev: ui.NewSignal(0), busy: ui.NewSignal(true), preview: make(chan struct{}, 2)}
	status := ui.NewSignal("正在核对内嵌图片…")
	a.work.dropArt = func(paths []string) { g.importFiles(paths, nil) }
	ui.OnCleanup(func() { a.work.dropArt = nil })
	version := e.fields.Peek()
	record := e.record
	go func() {
		pics, err := media.ReadPictures(ctx, record)
		if ctx.Err() != nil {
			return
		}
		a.c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				status.Set(err.Error())
				return
			}
			g.disk = pics
			if e.patch.Pictures != nil {
				pics = e.patch.Pictures
			} else if e.patch.ChangeCover {
				pics = pics.ReplaceMain(e.patch.Cover)
			}
			g.load(pics)
			g.busy.Set(false)
			status.Set("")
		})
	}()
	ui.DynamicOn(status.Get, func(info string) {
		if info != "" {
			ui.Text(info).Style(label, s.Padding(18), s.MaxLines(4))
			return
		}
		ui.Row().Style(grow, s.Gap(20), s.Align(s.Stretch)).Children(func() {
			g.sidebar()
			ui.DynamicOn(g.chosen.Get, func(x *pictureRow) {
				if x == nil {
					ui.Column().Style(grow, s.Gap(16), s.Align(s.Center), s.Justify(s.Center), border, s.Radius(8)).Children(func() {
						icon("image", 34).Style(s.TextColor(muted))
						ui.Text("拖入封面、封底或册页").Style(subhead)
						action("plus", "选择图片", gentle, func() { g.pick(nil) }).Disabled(g.busy.Get)
					})
					return
				}
				g.detail(e, x)
			})
		})
		ui.Row().Style(s.Gap(12), s.NoShrink(true), before, s.Padding(12, 0, 0, 0)).Children(func() {
			ui.Text(func() string {
				g.rev.Get()
				if g.busy.Get() {
					return "读取图片中…"
				}
				size := 0
				for _, r := range g.rows {
					size += len(r.original.Data)
				}
				return fmt.Sprintf("共 %d 张   ·   %s / 32 MiB", len(g.rows), bytesLabel(int64(size)))
			}).Style(caption, grow)
			action("rotate-ccw", "恢复文件原图", ghost, func() { g.load(g.disk) }).Disabled(g.busy.Get)
			action("", "取消", button, close)
			action("check-check", "暂存图片", primary, func() {
				if a.current.Peek() != e || a.writing.Peek() || e.fields.Peek() != version || e.stale {
					a.c.Toast("草稿或文件已改变，请重新打开")
					return
				}
				pics := g.list()
				if err := pics.Validate(); err != nil {
					a.notice(err)
					return
				}
				close()
				if pics.Equal(g.disk) {
					e.patch.ChangeCover = false
					e.patch.Cover = nil
					e.patch.Pictures = nil
					e.patch.PictureBase = ""
					a.thumbs.showActive(e)
					a.changed(e)
					e.version.Update(inc)
				} else {
					patch := pics.Patch()
					patch.PictureBase = g.disk.Origin()
					a.apply(e, patch)
				}
				a.c.Toast(keyText("图片已暂存，Ctrl+Z 可撤销"))
			}).Disabled(g.busy.Get)
		})
	})
}
