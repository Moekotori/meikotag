//go:build !windows || !cgo

package uiapp

const supportsPinyin = false

func preferPinyin() bool { return false }
