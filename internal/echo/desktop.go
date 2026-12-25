package echo

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Use the same user data root as the desktop ECHO library. A custom index or
// a portable app directory must not change where the other process looks.
func dataRoot() string {
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(dir) {
			return dir
		}
	case "darwin":
		if dir, err := os.UserConfigDir(); err == nil && filepath.IsAbs(dir) {
			return dir
		}
	case "linux":
		if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
			return dir
		}
		if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
			return filepath.Join(home, ".local", "share")
		}
	}
	return ""
}

func desktopFile(name string) string {
	if dir := dataRoot(); dir != "" {
		return filepath.Join(dir, "MeikoTag", name)
	}
	return ""
}

// RegisterEditor advertises only our executable. ECHO also supports an older
// unversioned Windows registration for argument-based launches.
func RegisterEditor() {
	exe, err := os.Executable()
	if err == nil {
		registerEditor(exe)
	}
}

func registerEditor(exe string) {
	name := desktopFile("echo.path")
	if name == "" || !filepath.IsAbs(exe) || !utf8.ValidString(exe) || strings.ContainsAny(exe, "\r\n\x00") {
		return
	}
	base := filepath.Base(exe)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(base, "MeikoTag.exe") {
			return
		}
	} else if base != "MeikoTag" && base != "meikotag" {
		return
	}
	data := "v1\n" + exe
	if st, err := os.Lstat(name); err == nil && st.Mode().IsRegular() && st.Size() == int64(len(data)) {
		if f, err := os.Open(name); err == nil {
			old, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
			f.Close()
			if err == nil && string(old) == data {
				return
			}
		}
	}
	dir := filepath.Dir(name)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".echo-path-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(data)
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), name)
	}
}
