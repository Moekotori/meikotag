package uiapp

import "github.com/egoist/mygo/ui"

// Count only the items controlled by this checkbox, including off-screen rows.
func selectAllBox(label string, counts func() (int, int), change func(bool)) ui.Element {
	state := ui.NewSignal(ui.CheckOff)
	empty := ui.NewSignal(false)
	var current ui.CheckState
	ui.Effect(func() {
		selected, total := counts()
		empty.Set(total == 0)
		switch selected {
		case 0:
			current = ui.CheckOff
		case total:
			current = ui.CheckOn
		default:
			current = ui.CheckMixed
		}
		state.Set(current)
	})
	return ui.CheckboxState(state, label).Disabled(empty.Get).OnChange(func() {
		on := state.Peek() == ui.CheckOn
		// A confirmation dialog can defer or cancel the requested change.
		state.Set(current)
		change(on)
	})
}

func selectAllFlags(label string, flags []*ui.Signal[bool]) ui.Element {
	return selectAllBox(label, func() (int, int) {
		n := 0
		for _, flag := range flags {
			if flag.Get() {
				n++
			}
		}
		return n, len(flags)
	}, func(on bool) { setFlags(flags, on) })
}

func setFlags(flags []*ui.Signal[bool], on bool) {
	for _, flag := range flags {
		flag.Set(on)
	}
}
