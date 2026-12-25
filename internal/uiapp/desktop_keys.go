package uiapp

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Leave Hide, Minimize, Spotlight and the app switcher to macOS.
func rulesModifiers() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Cmd | ui.Shift
	}
	return ui.Cmd
}

func matchKey() ui.Key {
	if ui.Cmd == ui.Super {
		return ui.KeyU
	}
	return ui.KeyM
}

// Command-Option-D toggles the Dock.
func discModifiers() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Ctrl | ui.Shift
	}
	return ui.Cmd | ui.Alt
}

func checkModifiers() ui.Modifiers {
	if ui.Cmd == ui.Super {
		return ui.Shift
	}
	return ui.Cmd
}

var macHints = strings.NewReplacer(
	"Ctrl+H", ui.ShortcutText(rulesModifiers(), ui.KeyH),
	"Ctrl+M", ui.ShortcutText(ui.Cmd, matchKey()),
	"Ctrl+空格", "⇧空格", "Ctrl+Space", "⇧Space",
	"Ctrl+Tab", "⌃Tab", "Ctrl+Shift+Tab", "⌃⇧Tab",
	"Ctrl+Enter", "⌘↩", "Ctrl+Shift+", "⇧⌘", "Ctrl+Alt+", "⌥⌘", "Ctrl+", "⌘",
	"Ctrl + Shift + ", "⇧⌘", "Ctrl + ", "⌘", "Ctrl / Shift + 点击", "⌘ / ⇧ + 点击",
	"Alt+", "⌥", "Alt + ", "⌥",
)

// Only process static labels, never tag contents or user-provided names.
func keyText(text string) string {
	if ui.Cmd != ui.Super {
		return text
	}
	return macHints.Replace(text)
}
