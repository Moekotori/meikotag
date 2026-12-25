package main

import "path/filepath"

// Only the installed Linux launcher opts in to sharing the default window.
// Ordinary invocations, alternate indexes and ECHO keep independent lifetimes.
func desktopCommand(args []string) bool {
	return len(args) >= 2 && args[0] == "--desktop" && args[1] == "--"
}

func desktopPath(path, dir string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, path)
}
