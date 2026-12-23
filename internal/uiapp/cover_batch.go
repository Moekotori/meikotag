package uiapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/artwork"
	"meikotag/internal/media"
)

type artInput struct {
	name string
	data []byte
}

type artworkSettings struct {
	adjust         artwork.Adjustments
	input          *artInput // nil uses each track's own embedded cover
	empty, smaller bool
}
type artworkJob struct {
	artworkSettings
	cache  map[[32]byte][]byte
	shared []byte
}

func adjustArtwork(ctx context.Context, data []byte, o artwork.Adjustments) ([]byte, error) {
	if _, err := media.CheckCover(data); err != nil {
		return nil, err
	}
	if o == (artwork.Adjustments{}) {
		return data, ctx.Err()
	}
	select {
	case largeArtwork <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-largeArtwork }()
	out, err := artwork.Adjust(ctx, data, o, media.MaxCover)
	if err != nil {
		return nil, err
	}
	if _, err = media.CheckCover(out); err != nil {
		return nil, err
	}
	return out, nil
}

// One job belongs to one serial review. Repeated album images share their
// encoded output and are charged to the preview budget only once.
func (j *artworkJob) propose(ctx context.Context, r media.Record, budget *int) (media.Patch, string, error) {
	var p media.Patch
	if err := ctx.Err(); err != nil {
		return p, "", err
	}
	if j.input != nil && j.empty && r.HasCover {
		return p, "已有封面", nil
	}
	data := r.Cover
	if j.input != nil {
		data = j.input.data
	}
	if len(data) == 0 {
		if r.HasCover {
			return p, "", errors.New("此文件的图片无法读取")
		}
		return p, "无封面", nil
	}
	next := j.shared
	var key [32]byte
	if j.input == nil {
		key = sha256.Sum256(data)
		next = j.cache[key]
	}
	if next == nil {
		out, err := adjustArtwork(ctx, data, j.adjust)
		if err != nil {
			return p, "", err
		}
		if j.input == nil && bytes.Equal(out, data) {
			return p, "已符合设置", nil
		}
		if j.input == nil && j.smaller && len(out) >= len(data) {
			return p, "处理后未减小，保留原图", nil
		}
		*budget -= len(out)
		if *budget < 0 {
			return p, "", errors.New("封面超过本次预览容量，请分批处理")
		}
		next = out
		if j.input != nil {
			j.shared = out
		} else {
			if j.cache == nil {
				j.cache = make(map[[32]byte][]byte)
			}
			j.cache[key] = out
		}
	}
	if bytes.Equal(next, r.Cover) {
		return p, "封面相同", nil
	}
	p.ChangeCover = true
	p.Cover = next
	note := "新增 " + bytesLabel(int64(len(next)))
	if len(r.Cover) > 0 {
		note = bytesLabel(int64(len(r.Cover))) + " → " + bytesLabel(int64(len(next)))
	}
	return p, note, nil
}

func (a *App) singleArt(e *editor) {
	if a.current.Peek() != e || !a.canWrite() {
		return
	}
	a.work.dialog.Set(&sheetRequest{initial: recipe{Mode: artworkMode}, ids: []int64{e.record.ID}})
}

func containedImage(b *ui.Bitmap, side float32) {
	ui.Box().Style(s.Width(side), s.Height(side), s.Radius(6), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center), s.Background(mist)).Children(func() {
		if b != nil {
			ui.Image(b).Fit(ui.Contain).Style(s.Width(side), s.Height(side))
		} else {
			icon("image", 24).Style(s.TextColor(muted))
		}
	})
}

func (a *App) artworkDialog(req *sheetRequest, panel ui.Element) {
	initial := artworkSettings{adjust: a.choices.Adjust, smaller: a.choices.Smaller, empty: a.choices.MissingArt}
	if req.art != nil {
		initial = *req.art
	}
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	form := newArtworkForm(initial)
	cur := a.current.Peek()
	own := a.sampleCover(ctx, req.ids, cur)
	example := a.watchArtwork(ctx, form.settings, own)
	close := func() { a.work.dialog.Set(nil) }
	panel.Style(s.Width(744), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(93)), s.Padding(22), s.Gap(12), s.Radius(13), enter)
	heading := modeLabel(artworkMode) + "  ·  " + count(len(req.ids)) + " 首"
	sourceTitle, pickTitle := "逐首调整原图", "选择共用图片"
	if len(req.ids) == 1 {
		heading = "调整封面"
		sourceTitle, pickTitle = "当前主图", "选择图片"
	}
	dialogTitle("image", heading, close)
	a.artworkSource(ctx, form, cur, len(req.ids), sourceTitle, pickTitle)
	form.adjustments()
	ui.DynamicOn(example.Get, artworkComparison)
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("先核对每首歌的差异，再暂存到草稿。").Style(caption, grow)
		action("", "取消", button, close)
		dialogAction("table-2", "预览差异", func() {
			settings := ui.Untrack(form.settings)
			if !settings.valid() {
				a.notice(fmt.Errorf("最长边为 0–4096 像素，JPEG 品质为 1–100"))
				return
			}
			close()
			back := *req
			back.art = &settings
			a.preparePlan(planOptions{mode: artworkMode, ids: req.ids, artwork: &artworkJob{artworkSettings: settings}, backTo: &back})
		}, form.pending.Get)
	})
}

type artworkForm struct {
	input                           *ui.Signal[*artInput]
	edge, quality, format           *ui.Signal[string]
	square, empty, smaller, pending *ui.Signal[bool]
}

func newArtworkForm(initial artworkSettings) *artworkForm {
	return &artworkForm{
		input:   ui.NewSignal(initial.input),
		edge:    ui.NewSignal(strconv.Itoa(initial.adjust.Longest)),
		quality: ui.NewSignal(strconv.Itoa(initial.adjust.Quality)),
		format:  ui.NewSignal(initial.adjust.Format),
		square:  ui.NewSignal(initial.adjust.Square),
		empty:   ui.NewSignal(initial.empty),
		smaller: ui.NewSignal(initial.smaller),
		pending: ui.NewSignal(false),
	}
}

func (o artworkSettings) valid() bool {
	return o.adjust.Longest >= 0 && o.adjust.Longest <= 4096 && o.adjust.Quality >= 1 && o.adjust.Quality <= 100
}

func (f *artworkForm) settings() artworkSettings {
	size, err := strconv.Atoi(strings.TrimSpace(f.edge.Get()))
	if err != nil {
		size = -1
	}
	q, err := strconv.Atoi(strings.TrimSpace(f.quality.Get()))
	if f.format.Get() != "jpeg" {
		q = 90
	} else if err != nil || q == 0 {
		q = -1
	}
	return artworkSettings{adjust: artwork.Adjustments{Longest: size, Quality: q, Format: f.format.Get(), Square: f.square.Get()}, input: f.input.Get(), empty: f.empty.Get(), smaller: f.smaller.Get()}
}

func (f *artworkForm) useImage(name string, raw []byte) {
	f.input.Set(&artInput{name: name, data: raw})
	f.edge.Set("0")
	f.format.Set("")
	f.square.Set(false)
}

func (a *App) artworkSource(ctx context.Context, f *artworkForm, cur *editor, n int, sourceTitle, pickTitle string) {
	useFile := func(path string) {
		if path == "" || f.pending.Peek() {
			return
		}
		f.pending.Set(true)
		go func() {
			raw, err := media.LoadCover(path)
			a.c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				f.pending.Set(false)
				if err != nil {
					a.notice(err)
					return
				}
				f.useImage(filepath.Base(path), raw)
			})
		}()
	}
	a.work.dropArt = func(paths []string) {
		if len(paths) != 1 {
			a.c.Toast("请拖入一张共用图片，多张图片请用「管理多图」")
			return
		}
		useFile(paths[0])
	}
	ui.OnCleanup(func() { a.work.dropArt = nil })
	ui.Row().Style(s.Gap(8)).Children(func() {
		action("", sourceTitle, ghost, func() { f.input.Set(nil) }).Style(smallStyle, s.When(func() bool { return f.input.Get() == nil }, s.TextColor(blue), s.Background(tint)))
		action("folder-open", pickTitle, button, func() {
			useFile(a.chooseFile("选择封面", []string{"jpg", "jpeg", "png", "webp", "gif"}))
		}).Style(smallStyle).Disabled(f.pending.Get)
		if cur != nil && len(cur.art()) > 0 && n > 1 {
			action("", "使用当前歌曲封面", button, func() {
				f.useImage(cur.record.DisplayTitle(), cur.art())
			}).Style(smallStyle)
		}
		ui.Spacer()
		ui.Show(func() bool { return f.input.Get() != nil }, func() { ui.Checkbox(f.empty, "只补缺图") }, func() { ui.Checkbox(f.smaller, "仅在体积减小时替换") })
	})
	ui.DynamicOn(f.input.Get, func(src *artInput) {
		line := "只处理已有主图。可拖入一张图片供选区共用。"
		if n == 1 {
			line = "调整后只替换主图，保留其他图片。也可以拖入新图。"
		}
		if src != nil {
			line = "共用图片    " + src.name
		}
		ui.Text(line).Style(caption, s.MaxLines(1)).Tooltip(line)
	})
}

func (f *artworkForm) adjustments() {
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("最长边").Style(label)
		ui.TextInput(f.edge).Placeholder("像素").Label("封面最长边").Style(fieldStyle, s.Width(80))
		ui.Text("输出").Style(label)
		ui.SelectNamed(f.format, []string{"", "jpeg", "png"}, func(v string) string {
			if v == "" {
				return "沿用格式"
			}
			return strings.ToUpper(v)
		}).Style(s.Width(122)).Label("封面输出格式")
		ui.Text("JPEG 品质").Style(label)
		ui.TextInput(f.quality).Label("JPEG 品质").Style(fieldStyle, s.Width(66)).Disabled(func() bool { return f.format.Get() != "jpeg" }).Tooltip("选择 JPEG 输出后可调整品质，1–100")
		ui.Spacer()
		ui.Checkbox(f.square, "居中裁方")
	})
	ui.Row().Style(s.Gap(4)).Children(func() {
		for _, size := range []string{"0", "600", "1200", "2000"} {
			label := size
			if size == "0" {
				label = "原尺寸"
			}
			action("", label, ghost, func() { f.edge.Set(size) }).Style(smallStyle, s.Height(26), s.When(func() bool { return f.edge.Get() == size }, s.Background(tint), s.TextColor(blue)))
		}
		ui.Spacer()
		ui.Text("不放大。JPEG 以白色填充透明区域，动图转码取首帧。").Style(caption)
	})
}

func artworkComparison(v *artExample) {
	ui.Row().Style(s.Height(203), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(8, 0), border, s.Radius(9)).Children(func() {
		if v.problem != "" {
			ui.Text(v.problem).Style(label, s.MaxLines(2))
			return
		}
		show := func(b *ui.Bitmap, label string) {
			ui.Column().Style(s.Gap(9), s.Align(s.Center), s.Width(266)).Children(func() {
				containedImage(b, 140)
				ui.Text(label).Style(caption, figures).Tooltip(label)
			})
		}
		show(v.before, v.from)
		ui.Column().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
			icon("arrow-right", 20).Style(s.TextColor(blue))
			tag(v.delta, blue, tint)
		})
		show(v.after, v.to)
	})
}
