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
	"time"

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
		return p, "已有内嵌封面", nil
	}
	data := r.Cover
	if j.input != nil {
		data = j.input.data
	}
	if len(data) == 0 {
		if r.HasCover {
			return p, "", errors.New("此文件的图片无法读取")
		}
		return p, "无内嵌封面", nil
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

type artExample struct {
	before, after     *ui.Bitmap
	from, to, problem string
	delta             string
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
	cur := a.current.Peek()
	input := ui.NewSignal(initial.input)
	edge := ui.NewSignal(strconv.Itoa(initial.adjust.Longest))
	quality := ui.NewSignal(strconv.Itoa(initial.adjust.Quality))
	format := ui.NewSignal(initial.adjust.Format)
	square := ui.NewSignal(initial.adjust.Square)
	empty := ui.NewSignal(initial.empty)
	smaller := ui.NewSignal(initial.smaller)
	pending := ui.NewSignal(false)
	example := ui.NewSignal(&artExample{problem: "正在准备示例…"})
	own := ui.NewSignal[*artInput](nil)
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	if cur != nil && len(cur.art()) > 0 {
		for _, id := range req.ids {
			if id == cur.record.ID {
				own.Set(&artInput{cur.record.DisplayTitle(), cur.art()})
				break
			}
		}
	}
	if own.Peek() == nil {
		ids := req.ids[:min(len(req.ids), 6)]
		drafts := make(changeset)
		for _, id := range ids {
			drafts[id] = a.drafts[id]
		}
		go func() {
			sample := &artInput{}
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				t, err := a.db.Track(id)
				if err != nil {
					continue
				}
				raw := drafts[id].patch.Cover
				if !drafts[id].patch.ChangeCover {
					raw, _ = media.ReadCover(t.Path)
				}
				if len(raw) > 0 {
					sample = &artInput{t.DisplayTitle(), raw}
					break
				}
			}
			a.c.Post(func() {
				if ctx.Err() == nil {
					own.Set(sample)
				}
			})
		}()
	}
	read := func() artworkSettings {
		size, err := strconv.Atoi(strings.TrimSpace(edge.Get()))
		if err != nil {
			size = -1
		}
		q, err := strconv.Atoi(strings.TrimSpace(quality.Get()))
		if format.Get() != "jpeg" {
			q = 90
		} else if err != nil || q == 0 {
			q = -1
		}
		return artworkSettings{adjust: artwork.Adjustments{Longest: size, Quality: q, Format: format.Get(), Square: square.Get()}, input: input.Get(), empty: empty.Get(), smaller: smaller.Get()}
	}
	type sampleInput struct {
		artworkSettings
		image *artInput
	}
	ui.Watch(func() sampleInput {
		settings := read()
		src := settings.input
		if src == nil {
			src = own.Get()
		}
		return sampleInput{settings, src}
	}, func(state, _ sampleInput) {
		o := state.adjust
		c := &a.choices
		if o.Longest >= 0 && o.Longest <= 4096 && o.Quality >= 1 && o.Quality <= 100 && (o != c.Adjust || state.empty != c.MissingArt || state.smaller != c.Smaller) {
			c.Adjust, c.MissingArt, c.Smaller = o, state.empty, state.smaller
			a.savePrefsSoon()
		}
		sub, stop := context.WithCancel(ctx)
		ui.OnCleanup(stop)
		if state.image == nil {
			return
		}
		if len(state.image.data) == 0 {
			example.Set(&artExample{problem: "选区前几首没有可预览的内嵌图，可选择本地图片。"})
			return
		}
		example.Set(&artExample{problem: "正在处理样图…"})
		go func() {
			select {
			case <-sub.Done():
				return
			case <-time.After(140 * time.Millisecond):
			}
			raw := state.image.data
			out, err := adjustArtwork(sub, raw, state.adjust)
			v := &artExample{}
			if err != nil {
				v.problem = err.Error()
			} else {
				v.before = decodeFor(sub, raw, 300)
				v.after = v.before
				if !bytes.Equal(out, raw) {
					v.after = decodeFor(sub, out, 300)
				}
				v.from = coverDescription(raw, true)
				v.to = coverDescription(out, true)
				switch {
				case len(out) < len(raw):
					v.delta = fmt.Sprintf("减小 %.0f%%", 100*float64(len(raw)-len(out))/float64(len(raw)))
				case len(out) > len(raw):
					v.delta = fmt.Sprintf("增大 %.0f%%", 100*float64(len(out)-len(raw))/float64(len(raw)))
				default:
					v.delta = "体积不变"
				}
				if state.input == nil && state.smaller && len(out) >= len(raw) {
					v.delta = "保留原图"
				}
			}
			if sub.Err() == nil {
				a.c.Post(func() {
					if sub.Err() == nil {
						example.Set(v)
					}
				})
			}
		}()
	})
	close := func() { a.work.dialog.Set(nil) }
	panel.Style(s.Width(744), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(93)), s.Padding(22), s.Gap(12), s.Radius(13), enter)
	heading := artworkMode + "  ·  " + count(len(req.ids)) + " 首"
	sourceTitle, pickTitle := "逐首调整原图", "选择共用图片"
	if len(req.ids) == 1 {
		heading = "调整封面"
		sourceTitle, pickTitle = "当前主图", "选择图片"
	}
	dialogTitle("image", heading, close)
	useFile := func(path string) {
		if path == "" || pending.Peek() {
			return
		}
		pending.Set(true)
		go func() {
			raw, err := media.LoadCover(path)
			a.c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				pending.Set(false)
				if err != nil {
					a.notice(err)
					return
				}
				input.Set(&artInput{filepath.Base(path), raw})
				edge.Set("0")
				format.Set("")
				square.Set(false)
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
		action("", sourceTitle, ghost, func() { input.Set(nil) }).Style(smallStyle, s.When(func() bool { return input.Get() == nil }, s.TextColor(blue), s.Background(tint)))
		action("folder-open", pickTitle, button, func() {
			useFile(a.chooseFile("选择封面", []string{"jpg", "jpeg", "png", "webp", "gif"}))
		}).Style(smallStyle).Disabled(pending.Get)
		if cur != nil && len(cur.art()) > 0 && len(req.ids) > 1 {
			action("", "使用当前歌曲封面", button, func() {
				input.Set(&artInput{cur.record.DisplayTitle(), cur.art()})
				edge.Set("0")
				format.Set("")
				square.Set(false)
			}).Style(smallStyle)
		}
		ui.Spacer()
		ui.Show(func() bool { return input.Get() != nil }, func() { ui.Checkbox(empty, "只补缺图") }, func() { ui.Checkbox(smaller, "仅在体积减小时替换") })
	})
	ui.DynamicOn(input.Get, func(src *artInput) {
		line := "只处理已有主图。可拖入一张图片供选区共用。"
		if len(req.ids) == 1 {
			line = "调整后只替换主图，保留其他内嵌图片。也可以拖入新图。"
		}
		if src != nil {
			line = "共用图片    " + src.name
		}
		ui.Text(line).Style(caption, s.MaxLines(1)).Tooltip(line)
	})
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("最长边").Style(label)
		ui.TextInput(edge).Placeholder("像素").Label("封面最长边").Style(fieldStyle, s.Width(80))
		ui.Text("输出").Style(label)
		ui.SelectNamed(format, []string{"", "jpeg", "png"}, func(v string) string {
			if v == "" {
				return "沿用格式"
			}
			return strings.ToUpper(v)
		}).Style(s.Width(122)).Label("封面输出格式")
		ui.Text("JPEG 品质").Style(label)
		ui.TextInput(quality).Label("JPEG 品质").Style(fieldStyle, s.Width(66)).Disabled(func() bool { return format.Get() != "jpeg" }).Tooltip("选择 JPEG 输出后可调整品质，1–100")
		ui.Spacer()
		ui.Checkbox(square, "居中裁方")
	})
	ui.Row().Style(s.Gap(4)).Children(func() {
		for _, size := range []string{"0", "600", "1200", "2000"} {
			label := size
			if size == "0" {
				label = "原尺寸"
			}
			action("", label, ghost, func() { edge.Set(size) }).Style(smallStyle, s.Height(26), s.When(func() bool { return edge.Get() == size }, s.Background(tint), s.TextColor(blue)))
		}
		ui.Spacer()
		ui.Text("不放大。JPEG 以白色填充透明区域，动图转码取首帧。").Style(caption)
	})
	ui.DynamicOn(example.Get, func(v *artExample) {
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
	})
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Text("先核对每首歌的差异，再暂存到草稿。").Style(caption, grow)
		action("", "取消", button, close)
		action("table-2", "预览差异", primary, func() {
			settings := ui.Untrack(read)
			o := settings.adjust
			if o.Longest < 0 || o.Longest > 4096 || o.Quality < 1 || o.Quality > 100 {
				a.notice(fmt.Errorf("最长边为 0–4096 像素，JPEG 品质为 1–100"))
				return
			}
			close()
			back := *req
			back.art = &settings
			a.preparePlan(planOptions{mode: artworkMode, ids: req.ids, artwork: &artworkJob{artworkSettings: settings}, backTo: &back})
		}).Disabled(pending.Get)
	})
}
