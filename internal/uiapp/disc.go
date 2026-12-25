package uiapp

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/analysis"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

const discMode = "抓轨日志与整轨 CUE"

type discClient interface {
	DiscAlbums(context.Context, match.TOC) ([]match.Album, error)
}
type discReview struct {
	text          string
	source        media.Record
	cue, original organize.CueSheet
	corrections   []media.Tags
	works         map[int][]media.Tags
	choices       map[int]int
	beforeWork    map[int]media.Tags
	toc           match.TOC
	candidates    []match.Album
	album         match.Album
	focus         int
	edit          *ui.Signal[int]
}

func parseDisc(text string, r media.Record) (discReview, error) {
	v := discReview{text: text}
	var e error
	if organize.IsCueSheet(text) {
		if r.Path == "" || r.Millis <= 0 {
			return v, errors.New("请只选中整轨音频，确认文件时长后再载入 CUE")
		}
		v.source = r
		v.cue, e = organize.ParseCueSheet(text)
		if e == nil {
			v.toc, e = v.cue.TOC(r.Millis)
		}
		if e == nil {
			last := len(v.cue.Tracks) - 1
			v.cue.Tracks[last].Millis = r.Millis - v.cue.StartMS(last)
			v.original = cloneCue(v.cue)
			v.corrections = make([]media.Tags, len(v.cue.Tracks))
		}
	} else {
		v.toc, e = organize.ParseRipperLog(text)
	}
	return v, e
}

func (a *App) discDialog(w *organizer, panel ui.Element) {
	if w.disc == nil {
		w.disc = &discReview{}
	}
	panel.Style(s.Width(1030), s.Height(709), s.MaxWidth(s.Percent(94)), s.MaxHeight(s.Percent(91)), s.Padding(21), s.Gap(12), s.Radius(13), enter)
	ctx, dispose := context.WithCancel(a.ctx)
	ui.OnCleanup(dispose)
	player := newPlayback(a)
	player.openSlot = a.player.openSlot
	ui.OnCleanup(player.reset)
	msg := ui.NewSignal("")
	busy := ui.NewSignal(false)
	rev := ui.NewSignal(0)
	raw := ui.NewSignal(w.disc.text)
	var stop context.CancelFunc
	close := func() {
		if busy.Peek() {
			if stop != nil {
				stop()
			}
			return
		}
		a.organizer.Set(nil)
	}
	dialogTitle("album", discMode, close)
	start := func(work func(context.Context) (func(), error)) {
		if busy.Peek() {
			return
		}
		player.reset()
		busy.Set(true)
		msg.Set("正在处理…")
		run, cancel := context.WithCancel(ctx)
		stop = cancel
		go func() {
			defer cancel()
			done, e := work(run)
			a.c.Post(func() {
				if ctx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				busy.Set(false)
				msg.Set("")
				if e != nil {
					msg.Set(e.Error())
					return
				}
				if done != nil {
					done()
				}
			})
		}()
	}
	var audio media.Record
	if e := a.current.Peek(); e != nil && len(w.ids) == 1 && w.ids[0] == e.record.ID {
		audio = e.record
	}
	load := func(path string) {
		text := raw.Peek()
		start(func(run context.Context) (func(), error) {
			if path != "" {
				v, e := readCatalogText(run, path)
				if e != nil {
					return nil, e
				}
				text = v
			}
			if len(text) > 4<<20 {
				return nil, errors.New("输入超过 4 MiB")
			}
			v, e := parseDisc(text, audio)
			return func() { w.disc = &v; raw.Set(text); rev.Update(inc) }, e
		})
	}
	lookup := func(v *discReview) {
		c, ok := a.online.(discClient)
		if !ok {
			msg.Set("此来源不支持 Disc ID 查询")
			return
		}
		start(func(run context.Context) (func(), error) {
			list, e := c.DiscAlbums(run, v.toc)
			return func() {
				v.candidates = list
				rev.Update(inc)
				msg.Set(fmt.Sprintf("找到 %d 个发行版本，请核对", len(list)))
			}, e
		})
	}
	empty := ui.NewSignal(true)
	choose := func(v *discReview, album match.Album) {
		client := a.online
		fill := empty.Peek()
		sheet := v.original
		start(func(run context.Context) (func(), error) {
			items, e := client.AlbumTracks(run, album)
			if e != nil {
				return nil, e
			}
			if len(items) != len(v.toc.Starts) {
				return nil, errors.New("发行曲数与光盘不一致")
			}
			if len(sheet.Tracks) == 0 {
				o := planOptions{mode: albumMode, ids: w.ids, empty: fill, returnTo: w}
				o.setCandidates(items)
				return func() { a.organizer.Set(nil); a.preparePlan(o) }, nil
			}
			tracks, e := cueRelease(sheet, items, fill)
			return func() {
				v.applyCueRelease(album, items, tracks)
				rev.Update(inc)
				msg.Set("已更新预览，保留手工修改。切换发行会重新从原 CUE 配对。")
			}, e
		})
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		action("file-text", "打开日志或 CUE", button, func() {
			if p := a.chooseFile("抓轨日志或 CUE", []string{"log", "txt", "cue"}); p != "" {
				load(p)
			}
		}).Disabled(busy.Get)
		source := fmt.Sprintf("已选 %d 首", len(w.ids))
		if audio.Path != "" {
			source = filepath.Base(audio.Path)
		}
		ui.Text(source).Style(caption, grow).Tooltip(audio.Path)
		ui.Checkbox(empty, "发行只填空").Disabled(busy.Get)
		ui.Show(busy.Get, func() { action("circle-stop", "停止", ghost, close).Style(smallStyle) })
	})
	ui.Show(func() bool { return msg.Get() != "" }, func() { ui.Text(msg.Get).Style(caption, s.MaxLines(3), s.SingleLine(false)).Tooltip(msg.Get) })
	ui.DynamicOn(rev.Get, func(_ int) {
		v := w.disc
		if len(v.toc.Starts) == 0 {
			ui.Text("粘贴 EAC、XLD 的完整扇区表或 MusicBrainz TOC。分轨时请先选中整轨音频，再打开单文件 CUE。").Style(caption, s.MaxLines(3))
			ui.TextArea(raw).Placeholder("Track | Start | Length | Start sector | End sector").Label("抓轨日志或 CUE 原文").Style(fieldStyle, grow)
			dialogAction("list-checks", "解析并校对", func() { load("") }, func() bool { return busy.Get() || strings.TrimSpace(raw.Get()) == "" })
			return
		}
		ui.Row().Style(s.Gap(9), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(fmt.Sprintf("%d 轨 · Disc ID  %s", len(v.toc.Starts), v.toc.DiscID())).Style(subhead, grow).Tooltip(v.toc.String())
			action("", "复制 TOC", ghost, func() { a.c.Clipboard().SetText(v.toc.String()) }).Style(smallStyle)
			action("", "重新输入", ghost, func() { player.reset(); w.disc = &discReview{}; rev.Update(inc) }).Style(smallStyle).Disabled(busy.Get)
			action("search", "查询实体发行", gentle, func() { lookup(v) }).Disabled(busy.Get)
		})
		ui.Row().Style(grow, s.Gap(14), s.Align(s.Stretch)).Children(func() {
			v.edit = ui.NewSignal(0)
			focus := v.trackList(player)
			ui.Column().Style(grow, s.Gap(10)).Children(func() {
				if len(v.candidates) > 0 {
					action("album", first(v.album.Title, "选择发行版本")+" · "+count(len(v.candidates)), button, nil).Disabled(busy.Get).Menu(func(m *ui.Menu) {
						for _, item := range v.candidates {
							m.Item(item.Title + " · " + item.Artist).Subtitle(strings.Join([]string{item.Date, item.Country, item.Catalog, item.ID}, " · ")).OnClick(func() { choose(v, item) })
						}
					})
				}
				if len(v.cue.Tracks) > 0 {
					v.cueControls(a, player, busy, start, msg, focus)
				} else {
					ui.Text("这些起点来自日志的扇区列。查询只向 MusicBrainz 提交 Disc ID。选择发行后可对照本地文件，按轨检查标签差异。").Style(label, s.SingleLine(false), s.MaxLines(6))
					ui.Text(v.toc.String()).Style(caption, s.SingleLine(false), s.MaxLines(9))
				}
			})
		})
	})
}

type discTask func(func(context.Context) (func(), error))

func exportCue(ctx context.Context, v *discReview, dir string, hidden bool) (int, error) {
	files, e := v.cue.SplitFiles(hidden)
	if e != nil {
		return 0, e
	}
	exe, e := analysis.Decoder()
	if e != nil {
		return 0, e
	}
	return media.ExportSplit(ctx, v.source, dir, files, func(ctx context.Context, stage string, starts []int64, names []string) error {
		return analysis.RenderSplit(ctx, exe, v.source.Path, stage, starts, names, v.source.Bits)
	})
}
func (a *App) chooseSplitFolder() string {
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true, Title: "选择 FLAC 分轨副本目录"})
	if e != nil {
		a.notice(e)
	}
	if len(paths) > 0 {
		return paths[0]
	}
	return ""
}
