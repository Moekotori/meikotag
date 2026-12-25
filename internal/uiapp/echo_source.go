package uiapp

import (
	"context"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

// Run discovery off the UI thread. A remembered path is
// only a hint and must still pass the Steam database checks.
func discoverEchoSources(lastPath string) ([]echo.Source, int) {
	found := echo.Discover()
	previous := slices.IndexFunc(found, func(s echo.Source) bool { return echo.SamePath(s.Path, lastPath) })
	if previous < 0 && filepath.IsAbs(lastPath) && echo.IsSteamLibrary(lastPath) {
		previous = len(found)
		found = append(found, echo.Source{Path: lastPath, Name: filepath.Base(filepath.Dir(lastPath)) + " / " + filepath.Base(lastPath)})
	}
	return found, previous
}

// Only add a browsed path to the menu after the caller has opened it.
func (a *App) echoSourceField(ctx context.Context, initial echo.Source) (*ui.Signal[echo.Source], func(echo.Source)) {
	sources := ui.NewSignalFunc([]echo.Source(nil), nil)
	current := ui.NewSignal(initial)
	checking := ui.NewSignal(true)
	lastPath := a.choices.EchoPath
	go func() {
		found, previous := discoverEchoSources(lastPath)
		a.c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			for _, manual := range sources.Peek() {
				if !slices.ContainsFunc(found, func(s echo.Source) bool { return echo.SamePath(s.Path, manual.Path) }) {
					found = append(found, manual)
				}
			}
			checking.Set(false)
			sources.Set(found)
			if current.Peek().Path == "" && len(found) > 0 {
				current.Set(found[max(0, previous)])
			}
		})
	}()
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text("曲库").Style(label, s.Width(52))
		ui.Button("").Style(button, grow, s.Height(40)).Label("选择 ECHO 曲库").Children(func() {
			ui.Text(func() string { return first(current.Get().Name, "请选择数据库") }).Style(grow, s.SingleLine(true))
			icon("chevron-down", 15)
		}).Menu(func(m *ui.Menu) {
			for _, src := range sources.Peek() {
				m.Item(src.Name).Subtitle(src.Path).Radio(src == current.Peek()).OnClick(func() { current.Set(src) })
			}
			if len(sources.Peek()) == 0 {
				m.Item("未发现默认曲库，请点浏览").Disabled(true)
			}
		})
		action("folder-open", "浏览", button, func() {
			path := a.chooseFile("选择 Steam 版 ECHO 的 library.sqlite", []string{"sqlite"})
			if path == "" {
				return
			}
			src := echo.Source{Name: filepath.Base(filepath.Dir(path)) + " / " + filepath.Base(path), Path: path}
			current.Set(src)
		})
	})
	ui.Text(func() string {
		if path := current.Get().Path; path != "" {
			return path
		}
		if checking.Get() {
			return "正在查找本机曲库…"
		}
		return "未找到本机曲库，请点「浏览」选择 ECHO 的 library.sqlite。"
	}).Style(caption, s.SingleLine(false), s.MaxLines(2)).Tooltip(func() string { return current.Get().Path })
	return current, func(src echo.Source) {
		if !slices.ContainsFunc(sources.Peek(), func(s echo.Source) bool { return echo.SamePath(s.Path, src.Path) }) {
			sources.Set(append(slices.Clone(sources.Peek()), src))
		}
	}
}
