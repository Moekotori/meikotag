package main

import (
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

// The top-level frame never edits text. When activated, it forwards focus
// to MyGoSurface, which associates the default IME context for a focused
// text control and releases it on blur. Avoid starting an input method
// just for the momentary focus on the non-editable outer window. Flags 0
// deliberately leave all child windows and the user's input settings alone.
func prepareHostInput(w *mygo.Window) {
	associate := windows.NewLazySystemDLL("imm32.dll").NewProc("ImmAssociateContextEx")
	if hwnd := w.NativeHandle(); hwnd != 0 && associate.Find() == nil {
		associate.Call(hwnd, 0, 0)
	}
}
