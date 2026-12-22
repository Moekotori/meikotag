//go:build !windows

package media

func fileToken(string) string { return "" }
