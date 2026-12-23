package uiapp

import (
	"context"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"path/filepath"
	"strconv"
)

func (a *App) fingerprintDialog(w *organizer, panel ui.Element) {
	panel.Style(s.Width(826), s.Height(648))
	client, ok := a.online.(acousticClient)
	if !ok || len(w.ids) != 1 {
		ui.Text("当前来源不支持单曲指纹识别").Style(caption)
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	state := ui.NewSignal(w.acoustic)
	busy := ui.NewSignal(false)
	key := ui.NewSignal("")
	index := ui.NewSignal(-1)
	info := ui.NewSignal("先选择录音，再选择发行版本和轨位。也可仅导入录音资料。")
	only := ui.NewSignal(w.acoustic == nil || w.empty)
	run := func(msg string, do func() (*fingerprintState, error)) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		info.Set(msg)
		go func() {
			result, err := do()
			a.c.Post(func() {
				if ctx.Err() != nil || a.organizer.Peek() != w {
					return
				}
				busy.Set(false)
				if err != nil {
					info.Set(err.Error())
					return
				}
				key.Set("")
				index.Set(-1)
				state.Set(result)
				info.Set("请核对后手动选择，识别结果不会自动写入。")
			})
		}()
	}
	preview := func(v *fingerprintState, candidate match.Candidate) {
		empty := only.Peek()
		w.acoustic, w.empty = v, empty
		a.organizer.Set(nil)
		a.preparePlan(planOptions{mode: fingerprintMode, ids: w.ids, returnTo: w, textOp: func(_ int, r media.Record) (media.Patch, string, error) { return v.propose(candidate, empty, r) }})
	}
	ui.Column().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
		ui.Text("点击查询后，本机用 fpcalc 或 FFmpeg 提取前 120 秒的指纹。选定录音后可按 ID 查询 MusicBrainz。").Style(caption, s.SingleLine(false))
		ui.Text("只向 AcoustID 发送指纹、全曲时长和应用密钥。音频、文件名和标签留在本机。").Style(caption, s.SingleLine(false))
	})
	ui.Show(func() bool { return state.Get() == nil }, func() {
		ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
			hint := "AcoustID 应用密钥（仅用于本次查询）"
			if match.HasAcoustIDKey("") {
				hint = "已配置环境密钥，可直接查询"
			}
			ui.TextInput(key).Password(true).Label("AcoustID 应用密钥").Placeholder(hint).Style(fieldStyle, grow).Disabled(busy.Get)
			action("audio-lines", "提取并查询", primary, func() {
				secret := key.Peek()
				if !match.HasAcoustIDKey(secret) {
					info.Set("请填写应用密钥，可在 acoustid.org/new-application 注册。")
					return
				}
				run("正在提取本地指纹并查询录音…", func() (*fingerprintState, error) { return a.findRecording(ctx, client, w.ids[0], secret) })
			}).Disabled(busy.Get)
		})
		ui.Text("此功能仅查询，不提交录音关联。免费服务限非商业用途，商业使用请先取得相应服务授权。").Style(caption)
	})
	ui.DynamicOn(state.Get, func(v *fingerprintState) {
		if v == nil {
			ui.Column().Style(grow, s.Gap(8), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				icon("audio-lines", 36)
				if e := a.current.Peek(); e != nil && e.record.ID == w.ids[0] {
					ui.Text(filepath.Base(e.record.Path)).Style(subhead)
				}
				ui.Text("在本机计算指纹，查询前不会联网").Style(caption)
			})
			return
		}
		title := "1   确认录音"
		if v.hit != nil {
			title = "2   选择发行版本   ·   " + v.hit.Title
		}
		if len(v.choices) > 0 && v.choices[0].track != nil {
			title = "3   核对碟号与轨位"
		}
		ui.Text(fmt.Sprintf("%s    ·    %s    ·    %d 秒", title, filepath.Base(v.path), v.seconds)).Style(subhead, s.SingleLine(true))
		list := ui.List(v.choices, func(x recordingChoice) string {
			if x.recording != nil {
				return x.recording.ID
			}
			if x.album != nil {
				return x.album.ID
			}
			return x.track.ID + ":" + x.label
		}, func(x recordingChoice, row ui.ListRow) {
			active := func() bool { return row.Index() == index.Get() }
			ui.Column().Style(s.Height(66), s.Gap(6), s.Padding(10, 12), s.Hover(s.Background(hover)), s.When(active, s.Background(tint)), rowline, s.Cursor(s.CursorPointer)).OnClick(func() {
				if !busy.Peek() {
					index.Set(ui.Untrack(row.Index))
				}
			}).Children(func() {
				ui.Text(x.label).Style(label, s.SingleLine(true), s.When(active, s.TextColor(blue))).Tooltip(x.label)
				ui.Text(x.detail).Style(caption, s.SingleLine(true)).Tooltip(x.detail)
			})
		}).RowHeight(66)
		list.Style(grow, border, s.Radius(6)).Label("声学识别候选")
		candidateKeys(len(v.choices), index.Peek, func(i int) {
			if !busy.Peek() {
				index.Set(i)
				list.ScrollTo(i, 0)
			}
		})
		ui.Row().Style(s.Gap(9), s.NoShrink(true)).Children(func() {
			if v.prior != nil {
				action("arrow-left", "上一步", ghost, func() { index.Set(-1); state.Set(v.prior); info.Set("请选择候选") }).Disabled(busy.Get)
			}
			if v.next != 0 {
				action("arrow-right", "下页", ghost, func() {
					run("正在读取下一页发行版本…", func() (*fingerprintState, error) { return v.releases(ctx, client, v.hit, v.next) })
				}).Disabled(busy.Get).Tooltip("从第 " + strconv.Itoa(v.next+1) + " 个版本开始")
			}
			ui.Checkbox(only, "仅填空")
			ui.Spacer()
			off := func() bool { return busy.Get() || index.Get() < 0 || index.Get() >= len(v.choices) }
			if v.hit == nil {
				action("tag", "仅预览录音", button, func() { preview(v, v.choices[index.Peek()].recording.Candidate) }).Disabled(off)
				dialogAction("album", "确认录音，查发行", func() {
					h := v.choices[index.Peek()].recording
					run("正在按录音 ID 查发行…", func() (*fingerprintState, error) { return v.releases(ctx, client, h, 0) })
				}, off)
			} else if len(v.choices) > 0 && v.choices[0].album != nil {
				dialogAction("list-music", "选择此版轨位", func() {
					album := *v.choices[index.Peek()].album
					run("正在核对录音对应的轨位…", func() (*fingerprintState, error) { return v.tracks(ctx, a.online, album) })
				}, off)
			} else {
				dialogAction("check-check", "预览标签", func() { preview(v, *v.choices[index.Peek()].track) }, off)
			}
		})
	})
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Show(busy.Get, func() { ui.Spinner() })
		ui.Text(info.Get).Style(caption, grow, s.SingleLine(false), s.MaxLines(2)).Tooltip(info.Get)
		action("", "关闭", button, func() { a.organizer.Set(nil) })
	})
}
