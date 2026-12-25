package uiapp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"meikotag/internal/organize"
)

func cloneCue(src organize.CueSheet) organize.CueSheet {
	src.Tracks = slices.Clone(src.Tracks)
	for i := range src.Tracks {
		src.Tracks[i].Tags = src.Tracks[i].Tags.Copy()
	}
	return src
}

func cueRelease(sheet organize.CueSheet, items []match.Candidate, empty bool) ([]organize.Track, error) {
	if len(sheet.Tracks) == 0 || len(sheet.Tracks) != len(items) {
		return nil, errors.New("发行与 CUE 的轨数不一致")
	}
	out := cloneCue(sheet).Tracks
	for i, c := range items {
		n, total, ok := organize.Ordinal(c.Tags.First("TRACKNUMBER"), c.Tags.First("TRACKTOTAL"), true)
		if !ok || n != i+1 || total > 0 && total != len(out) {
			return nil, fmt.Errorf("第 %d 轨的发行轨位不一致", i+1)
		}
		t := out[i].Tags
		if why := match.EditionOf(t).Conflict(c.Edition(), false); why != "" {
			return nil, fmt.Errorf("第 %d 轨 · %s", i+1, why)
		}
		if a, b := t.First("ISRC"), c.Tags.First("ISRC"); a != "" && b != "" && !strings.EqualFold(strings.ReplaceAll(a, "-", ""), strings.ReplaceAll(b, "-", "")) {
			return nil, fmt.Errorf("第 %d 轨 ISRC 不一致", i+1)
		}
		if diff := c.Millis - out[i].Millis; c.Millis > 0 && out[i].Millis > 0 && (diff > 2500 || diff < -2500) {
			return nil, fmt.Errorf("第 %d 轨时长与发行不符，请核对音频和 CUE", i+1)
		}
		p := (match.Resolved{Candidate: c}).Values(match.OnlyTags, t, false, empty)
		maps.Copy(t, p.Tags.Copy())
	}
	return out, nil
}

// A second release selection starts from the parsed CUE, not metadata
// belonging to the previous version. Explicit edits survive both choices.
func (v *discReview) applyCueRelease(album match.Album, items []match.Candidate, tracks []organize.Track) {
	v.cue.Tracks = tracks
	v.album = album
	v.choices = map[int]int{}
	v.works = map[int][]media.Tags{}
	v.beforeWork = map[int]media.Tags{}
	for i, row := range tracks {
		for k, values := range v.corrections[i] {
			if len(values) == 0 {
				delete(row.Tags, k)
			} else {
				row.Tags[k] = slices.Clone(values)
			}
		}
		if len(items[i].Works) > 1 {
			v.beforeWork[i] = media.Tags{}
			for _, k := range []string{"WORK", "MUSICBRAINZ_WORKID"} {
				if values, ok := row.Tags[k]; ok {
					v.beforeWork[i][k] = values
				}
			}
			v.works[i] = items[i].Works
			v.choices[i] = -1
		}
	}
}
func (v *discReview) setCueWork(i, choice int) {
	t := v.cue.Tracks[i].Tags
	for _, k := range []string{"WORK", "MUSICBRAINZ_WORKID", "MOVEMENT", "MOVEMENTNUMBER", "MUSICBRAINZ_MOVEMENTID", "MUSICBRAINZ_PARENTWORKID"} {
		delete(t, k)
	}
	maps.Copy(t, workFields(v.beforeWork[i], v.works[i], choice))
	v.choices[i] = choice
}

func (v *discReview) trackList(player *playback) *ui.Signal[int] {
	ids := make([]int, len(v.toc.Starts))
	for i := range ids {
		ids[i] = i
	}
	focus := ui.NewSignal(v.focus)
	ui.Watch(focus.Get, func(i, old int) {
		if i >= 0 && i < len(ids) {
			v.focus = i
			if old != i {
				player.reset()
			}
		}
	})
	list := ui.List(ids, func(i int) int { return i }, func(i int, row ui.ListRow) {
		frame := v.toc.Starts[i]
		name := fmt.Sprintf("音轨 %02d", i+1)
		ui.Column().Style(s.Height(58), s.Padding(8, 13), s.Gap(3), rowline, s.When(row.Selected, s.Background(tint)), s.Hover(s.Background(hover))).Children(func() {
			ui.Text(func() string {
				if len(v.cue.Tracks) > i {
					v.edit.Get()
					if title := v.cue.Tracks[i].Tags.First("TITLE"); title != "" {
						return fmt.Sprintf("%02d   %s", i+1, title)
					}
				}
				return name
			}).Style(label)
			ui.Text(fmt.Sprintf("%s  ·  起点 %d 扇区", prettyTime((int64(frame-150)*1000+37)/75), frame)).Style(caption)
		})
	})
	list.RowHeight(58).Select(focus).SelectionColor(tint).Style(s.Width(s.Percent(42)), s.Background(mist)).Label("光盘轨道")
	return focus
}

func (v *discReview) cueControls(a *App, player *playback, busy *ui.Signal[bool], start discTask, msg *ui.Signal[string], focus *ui.Signal[int]) {
	hidden := ui.NewSignal(v.cue.Starts[0] > 0)
	ui.ScrollView().Style(grow, s.Gap(9), s.Padding(0, 6)).Children(func() {
		ui.Text("CUE 声明  " + v.cue.File).Style(caption).Tooltip(v.cue.File)
		if !strings.Contains(strings.ToLower(v.cue.File), strings.ToLower(filepath.Base(v.source.Path))) {
			ui.Text("文件名不一致。请确认当前音频与 CUE 属于同一张碟。").Style(caption, s.TextColor(amber), s.MaxLines(3), s.SingleLine(false))
		}
		ui.DynamicOn(focus.Get, func(i int) {
			if i < 0 || i >= len(v.cue.Tracks) {
				return
			}
			row := v.cue.Tracks[i]
			at, end := v.cue.StartMS(i), v.source.Millis
			if i+1 < len(v.cue.Tracks) {
				end = v.cue.StartMS(i + 1)
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(prettyTime(at)+"  –  "+prettyTime(end)).Style(label, grow)
				ui.DynamicOn(func() bool { return player.busy.Get() || player.playing.Get() }, func(on bool) {
					if on {
						action("circle-stop", "停止预听", ghost, player.reset).Style(smallStyle)
						return
					}
					action("play-solid", "预听本轨", gentle, func() {
						player.reset()
						a.player.reset()
						player.comparison = &editor{record: v.source}
						player.stopAt = end
						player.seek(at)
						player.toggle()
					}).Disabled(busy.Get).Style(smallStyle)
				})
			})
			for _, k := range []string{"TITLE", "ARTIST", "ALBUM"} {
				text := ui.NewSignal(fieldText(k, row.Tags[k]))
				ui.Text(fieldName(k)).Style(caption)
				ui.TextInput(text).Label("分轨"+fieldName(k)).OnChange(func() {
					if busy.Peek() {
						return
					}
					values := fieldValues(k, text.Peek())
					if v.corrections[i] == nil {
						v.corrections[i] = media.Tags{}
					}
					v.corrections[i][k] = slices.Clone(values)
					if len(values) > 0 {
						row.Tags[k] = values
					} else {
						delete(row.Tags, k)
					}
					v.edit.Update(inc)
				}).Disabled(busy.Get).Style(fieldStyle, s.NoShrink(true))
			}
			if parts := v.works[i]; len(parts) > 1 {
				action("list-music", fmt.Sprintf("选择作品和乐章 · %d 组", len(parts)), gentle, nil).Disabled(busy.Get).Style(smallStyle).Menu(func(m *ui.Menu) {
					workOptions(m, parts, v.choices[i], func(choice int) {
						if busy.Peek() {
							return
						}
						v.setCueWork(i, choice)
						v.edit.Update(inc)
					})
				})
				ui.Text(func() string {
					v.edit.Get()
					return first(row.Tags.First("MOVEMENT"), strings.Join(row.Tags["WORK"], " / "))
				}).Style(caption)
			}
			ui.Text(func() string {
				v.edit.Get()
				return fmt.Sprintf("共 %d 个标签  ·  %s", len(row.Tags), first(row.Tags.First("ISRC"), "无 ISRC"))
			}).Style(caption)
			detail := ui.NewSignal(false)
			ui.Checkbox(detail, "查看全部分轨标签")
			ui.Show(detail.Get, func() {
				ui.DynamicOn(v.edit.Get, func(_ int) {
					for _, k := range slices.Sorted(maps.Keys(row.Tags)) {
						value := fieldText(k, row.Tags[k])
						ui.Text(fieldName(k)+"    "+value).Style(caption, s.MaxLines(3), s.SingleLine(false), s.NoShrink(true)).Tooltip(k + "    " + value)
					}
				})
			})
		})
		if v.cue.Starts[0] > 0 {
			ui.Checkbox(hidden, "将第一轨之前的音频单独导出为 00 轨").Disabled(busy.Get)
		}
	})
	action("scissors", "导出 FLAC 分轨副本…", gentle, func() {
		snapshot := discReview{source: v.source, cue: cloneCue(v.cue)}
		include := hidden.Peek()
		files, e := snapshot.cue.SplitFiles(include)
		if e != nil {
			msg.Set(e.Error())
			return
		}
		player.reset()
		dir := a.chooseSplitFolder()
		if dir == "" {
			return
		}
		detail := fmt.Sprintf("将 %s 按 INDEX 01 分为 %d 个带标签的 FLAC 文件，保存到 %s。保留原件，遇到同名文件停止。", filepath.Base(snapshot.source.Path), len(files), dir)
		a.ask("确认导出分轨副本？", detail, "导出", func() {
			start(func(ctx context.Context) (func(), error) {
				n, e := exportCue(ctx, &snapshot, dir, include)
				if e != nil {
					return nil, fmt.Errorf("已导出 %d 轨 · %w", n, e)
				}
				return func() { msg.Set(fmt.Sprintf("已导出 %d 轨 · %s", n, dir)) }, nil
			})
		})
	}).Disabled(busy.Get)
}
