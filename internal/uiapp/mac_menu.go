package uiapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Build File from the active workspace bindings: Cmd+S saves a track in
// the library and saves a separate lyric when that document owns the view.
func (a *App) macMenuItems(groups []keyGroup, desk *lyricDesk) ([]*mygo.MenuItem, []*mygo.MenuItem) {
	var actions []*mygo.MenuItem
	action := func(k hotkey, accelerator string) *mygo.MenuItem {
		item := &mygo.MenuItem{Label: k.name, Accelerator: accelerator, Click: func(_ *mygo.MenuItem, w *mygo.Window) {
			if w != nil && w != a.win || a.ctx.Err() != nil {
				return
			}
			a.c.Post(func() {
				if a.ctx.Err() != nil || a.studio.Peek() != desk || a.menuBlocked(desk) {
					return
				}
				a.runKey(k)
			})
		}}
		actions = append(actions, item)
		return item
	}
	var file []*mygo.MenuItem
	add := func(mods ui.Modifiers, key ui.Key, accelerator string) {
		for _, group := range groups {
			for _, k := range group.keys {
				if k.mods == mods && k.key == key {
					file = append(file, action(k, accelerator))
					return
				}
			}
		}
	}
	add(ui.Cmd, ui.KeyO, "Cmd+O")
	add(ui.Cmd|ui.Shift, ui.KeyO, "Cmd+Shift+O")
	add(ui.Cmd|ui.Shift, ui.KeyL, "Cmd+Shift+L")
	file = append(file, mygo.Separator())
	add(ui.Cmd, ui.KeyS, "Cmd+S")
	add(ui.Cmd|ui.Shift, ui.KeyS, "Cmd+Shift+S")
	add(ui.Cmd|ui.Shift, ui.KeyE, "Cmd+Shift+E")
	file = append(file, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleClose})
	app := []*mygo.MenuItem{
		action(hotkey{name: "关于 " + Name, run: a.showAbout}, ""),
		mygo.Separator(),
		action(hotkey{name: "偏好设置…", mods: ui.Cmd, key: ui.KeyComma, run: a.openSettings}, "Cmd+,"),
		mygo.Separator(), {Role: mygo.RoleServices}, mygo.Separator(),
		{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide},
		mygo.Separator(), {Role: mygo.RoleQuit},
	}
	help := action(hotkey{name: "快捷键", key: ui.KeyF1, run: func() { a.help.Set(true) }}, "F1")
	return []*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: app},
		{Role: mygo.RoleFileMenu, Label: "文件", Submenu: file},
		{Role: mygo.RoleEditMenu, Label: "编辑"},
		{Role: mygo.RoleViewMenu, Label: "显示", Submenu: []*mygo.MenuItem{{Role: mygo.RoleToggleFullScreen}}},
		{Role: mygo.RoleWindowMenu, Label: "窗口"},
		{Role: mygo.RoleHelp, Label: "帮助", Submenu: []*mygo.MenuItem{help}},
	}, actions
}

func (a *App) menuBlocked(d *lyricDesk) bool {
	return a.inSettings() || a.dialogOpen() || a.openingLyric.Get() || a.writing.Get() || a.scanning.Get() ||
		d != nil && (d.replace.Get() || d.adjust.Get() || d.sourceOpen.Get() || d.importing.Get() != nil)
}

func (a *App) installMacMenu(groups []keyGroup) {
	d := a.studio.Peek()
	items, actions := a.macMenuItems(groups, d)
	disabled := a.menuBlocked(d)
	for _, item := range actions {
		item.Disabled = disabled
	}
	mygo.App.SetMenu(mygo.NewMenu(items))
	ui.Watch(func() bool { return a.menuBlocked(d) }, func(blocked, previous bool) {
		if blocked == previous {
			return
		}
		for _, item := range actions {
			item.SetEnabled(!blocked)
		}
	})
}
