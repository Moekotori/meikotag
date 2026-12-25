package uiapp

import (
	"context"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
	"meikotag/internal/analysis"
	"meikotag/internal/media"
	"meikotag/internal/organize"
	"strconv"
	"strings"
)

const toneMode = "分析 BPM 与调性"

type toneRequest struct {
	bpm, key, empty bool
	decode          func(context.Context, string, bool, bool) (analysis.TrackFeatures, error)
}
type toneResult struct {
	value    analysis.TrackFeatures
	bpm, key bool
}

func (a *App) toneDialog(w *organizer) {
	tempo := ui.NewSignal(w.tone == nil || w.tone.bpm)
	key := ui.NewSignal(w.tone == nil || w.tone.key)
	empty := ui.NewSignal(w.tone == nil || w.tone.empty)
	ui.Text("使用本机 FFmpeg 分析前 90 秒。只暂存你勾选的结果，未检测到的字段保持原样。").Style(caption, s.SingleLine(false), s.MaxLines(3))
	ui.Checkbox(tempo, "估计节拍速度 · BPM")
	ui.Checkbox(key, "估计大小调 · INITIALKEY")
	ui.Checkbox(empty, "仅分析空字段，保留已有值和草稿")
	ui.Text("弱节奏、转调或前奏较长时，估计可能不准。预览中可筛选待核对项、改半速或倍速，并单独调整调性。").Style(caption, s.SingleLine(false), s.MaxLines(3))
	ui.Row().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
		ui.Spacer()
		action("", "取消", button, func() { a.organizer.Set(nil) })
		dialogAction("audio-lines", "分析并预览", func() {
			exe, err := analysis.Decoder()
			if err != nil {
				a.notice(err)
				return
			}
			w.tone = &toneRequest{bpm: tempo.Peek(), key: key.Peek(), empty: empty.Peek(), decode: func(ctx context.Context, path string, b, k bool) (analysis.TrackFeatures, error) {
				return analysis.AnalyzeTrack(ctx, exe, path, b, k)
			}}
			a.organizer.Set(nil)
			a.preparePlan(planOptions{mode: toneMode, ids: w.ids, tone: w.tone, returnTo: w})
		}, func() bool { return !tempo.Get() && !key.Get() })
	})
}
func (req *toneRequest) measureRow(ctx context.Context, row *planFile, local media.Record) error {
	can := func(k string) bool {
		_, pending := row.before.patch.Tags[k]
		return !req.empty || (!pending && len(local.Tags[k]) == 0)
	}
	b, k := req.bpm && can("BPM"), req.key && can("INITIALKEY")
	if !b && !k {
		row.note = "已有值或草稿，已保留"
		return nil
	}
	v, err := req.decode(ctx, local.Path, b, k)
	if err != nil {
		return err
	}
	if stamp, e := media.FileStamp(local.Path); e != nil || stamp != local.Stamp {
		return media.ErrChanged
	}
	row.tone = &toneResult{value: v, bpm: b, key: k}
	return row.updateTone()
}

func (r *planFile) updateTone() error {
	o := r.tone
	v := o.value
	var notes, check []string
	next := media.Tags{}
	if o.bpm {
		if v.BPM > 0 {
			// MP4 tmpo is a positive integer, use the same portable value for ID3.
			next["BPM"] = []string{strconv.Itoa(int(math.Round(v.BPM)))}
			notes = append(notes, fmt.Sprintf("%.1f BPM · %s", v.BPM, toneScore(v.TempoConfidence)))
		}
		if v.BPM <= 0 {
			check = append(check, "未识别节拍")
		} else if v.TempoConfidence < .8 {
			check = append(check, "节拍待核对")
		}
	}
	if o.key {
		if v.Key != "" {
			next["INITIALKEY"] = []string{v.Key}
			notes = append(notes, v.Key+" · "+toneScore(v.KeyConfidence))
		}
		if v.Key == "" {
			check = append(check, "调性不明确")
		} else if v.KeyConfidence < .77 {
			check = append(check, "调性待核对")
		}
	}
	p, err := organize.CellPatch(r.local().Tags, next, false)
	if err != nil {
		return err
	}
	r.proposal = p
	r.note = strings.Join(notes, "   /   ")
	r.caution = strings.Join(check, "、")
	if r.note == "" {
		r.note = r.caution
	}
	r.selected = r.ready() && r.caution == ""
	return nil
}
func toneScore(v float64) string {
	if v > 1 {
		return "手动"
	}
	return fmt.Sprintf("置信度 %.0f%%", 100*v)
}
func (a *App) toneControls(p *reviewPlan, r *planFile) {
	o := r.tone
	v := &o.value
	refresh := func() {
		if err := r.updateTone(); err != nil {
			a.notice(err)
			return
		}
		p.rev.Update(inc)
	}
	ui.Row().Style(s.Gap(7), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		if o.bpm {
			raw := ui.NewSignal("")
			if v.BPM > 0 {
				raw.Set(strconv.FormatFloat(v.BPM, 'f', -1, 64))
			}
			ui.TextInput(raw).Style(fieldStyle, s.Width(78)).Label("自定 BPM").Placeholder("BPM")
			apply := func(factor float64) {
				n, err := strconv.ParseFloat(strings.TrimSpace(raw.Peek()), 64)
				n *= factor
				if err != nil || !(n >= 1 && n <= 999) {
					a.c.Toast("请输入 1 到 999 的 BPM")
					return
				}
				v.BPM = math.Round(n*10) / 10
				v.TempoConfidence = 2
				refresh()
			}
			for i, name := range []string{"半速", "倍速", "采用"} {
				action("", name, ghost, func() { apply([]float64{.5, 2, 1}[i]) }).Style(smallStyle)
			}
		}
		if o.key {
			action("music-2", first(v.Key, "选择调性"), gentle, nil).Style(smallStyle).Menu(func(m *ui.Menu) {
				for _, suffix := range []string{"", "m"} {
					title := "大调"
					if suffix == "m" {
						title = "小调"
					}
					m.Submenu(title, func(sub *ui.Menu) {
						for _, note := range strings.Fields("C C# D Eb E F F# G Ab A Bb B") {
							k := note + suffix
							sub.Item(k).Checked(v.Key == k).OnClick(func() { v.Key = k; v.KeyConfidence = 2; refresh() })
						}
					})
				}
			})
		}
	})
}
