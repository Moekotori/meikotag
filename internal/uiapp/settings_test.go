package uiapp

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/lyrics"
)

func TestSettingsNavigation(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek()
	})
	e, list := a.current.Peek(), a.list
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "偏好设置")
	if tt.HasText("添加文件夹") || !tt.HasText("保存与备份") {
		t.Fatal("settings should replace the workspace", tt.Texts())
	}
	if !tt.HasExactText("同时匹配") || tt.HasExactText("并发") || strings.Count(strings.Join(tt.Texts(), " "), "v"+Version) != 1 {
		t.Fatal("duplicate or missing settings labels", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	clickControl(t, tt, "主题与背景")
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("联网补全") || tt.HasText("主题库") {
		t.Fatal("escape should return to settings", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("添加文件夹") || a.list != list || a.current.Peek() != e || !a.selectAll.Peek() {
		t.Fatal("workspace or selection lost")
	}
	tt.Key(0, ui.KeyEscape)
	a.c.Post(func() {
		a.set(e, lyrics.Main, []string{"[00:00.100]测试"})
		a.openDesk(e)
	})
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("逐字") })
	d := a.studio.Peek()
	clickControl(t, tt, "偏好设置")
	tt.Key(ui.Alt, ui.KeyRight)
	clickControl(t, tt, "返回")
	if a.studio.Peek() != d || !tt.HasText("逐字") || d.selected().Start != 100 {
		t.Fatal("lyrics workspace changed while in settings")
	}
}
