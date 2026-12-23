package uiapp

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

func (a *App) thresholdRow() {
	value := ui.NewSignal(float64(a.threshold.Peek()))
	ui.Watch(a.threshold.Get, func(n, _ int) { value.Set(float64(n)) })
	ui.Row().Style(s.Height(32), s.Gap(12), s.NoShrink(true)).Children(func() {
		ui.Text("最低匹配度").Style(label)
		ui.StepSlider(value, 1, 100, 1).Label("调节最低匹配度").Style(grow).OnChange(func() {
			a.threshold.Set(match.Threshold(int(value.Peek())))
			a.savePrefsSoon()
		})
		a.thresholdPicker(nil)
	})
}

func (a *App) thresholdPicker(p *matchPanel) {
	ui.Button(func() string { return fmt.Sprintf("≥ %d%%", a.threshold.Get()) }).
		Label("选择最低匹配度").Style(gentle, smallStyle, figures, s.Width(78), s.NoShrink(true)).
		Tooltip("自动匹配最低分，单曲和批量共用。可在偏好设置里逐分调节。").
		Menu(func(m *ui.Menu) {
			for _, value := range []int{80, 85, 90, 95, match.DefaultThreshold, 100} {
				name := fmt.Sprintf("%d%%", value)
				if value == match.DefaultThreshold {
					name += "  ·  默认"
				}
				m.Item(name).Checked(a.threshold.Peek() == value).OnClick(func() {
					a.threshold.Set(value)
					a.savePrefs()
					if p != nil {
						a.recheckAutomatic(p)
					}
				})
			}
		})
}

// A preview can arrive ahead of the other sources. Do not make it
// submittable by default before we know whether versions conflict.
func (a *App) defaultBlock(p *matchPanel, c match.Candidate) string {
	result := p.result.Peek()
	if result == nil || result.Finished < result.Total {
		return "等待其他来源返回"
	}
	if p.lastScope != "" && (p.query != p.lastQuery || p.scope.Peek() != p.lastScope ||
		p.lastQuery.Title != strings.TrimSpace(p.title.Peek()) || p.lastQuery.Artist != strings.TrimSpace(p.artist.Peek())) {
		return "检索条件已修改"
	}
	lyricsOnly := p.scope.Peek() == match.OnlyLyrics
	if reason := c.Score.Conflict(lyricsOnly); reason != "" {
		return reason
	}
	minimum := match.Threshold(a.threshold.Peek())
	if c.Score.Total < minimum {
		return fmt.Sprintf("匹配度 %d%%，低于设定的 %d%%", c.Score.Total, minimum)
	}
	if !p.manual {
		_, reason := match.Automatic(result.List, minimum, lyricsOnly)
		return reason
	}
	return ""
}

// Changing a threshold must not repeat a network query, discard manual
// choices or apply an earlier result while other sources are still pending.
func (a *App) recheckAutomatic(p *matchPanel) {
	p.automatic = false
	if p.manual || a.popMatch.Peek() != p {
		return
	}
	result := p.result.Peek()
	if result == nil || result.Finished != result.Total || len(result.List) == 0 {
		return
	}
	winner := result.List[0]
	p.reason.Set("")
	ready := p.selected.Peek() == candidateKey(winner) && p.detail.Peek() != nil
	if ready {
		a.selectDefaults(p)
	}
	if !a.auto.Peek() || p.review != nil || p.track().Format == media.SACD || a.defaultBlock(p, winner) != "" {
		return
	}
	p.automatic = true
	if ready {
		a.finishAutomatic(p)
	}
}

func (a *App) confidence(score match.Evidence, scope string) s.Attr {
	return s.Of(s.TextColor(amber), s.When(func() bool {
		return score.Total >= a.threshold.Get() && score.Conflict(scope == match.OnlyLyrics) == ""
	}, s.TextColor(green)))
}
