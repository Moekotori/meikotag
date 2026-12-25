package filemove

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// os.Rename supports long music library paths. Use the same extended form
// for direct Win32 calls, including the staged file and UNC shares.
func WindowsPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil || strings.HasPrefix(path, `\\?\`) || strings.HasPrefix(path, `\\.\`) {
		return path, err
	}
	if rest, unc := strings.CutPrefix(path, `\\`); unc {
		return `\\?\UNC\` + rest, nil
	}
	return `\\?\` + path, nil
}

// MoveFile without REPLACE_EXISTING also works on volumes lacking hard links.
func New(from, to string) error {
	src, e := WindowsPath(from)
	if e != nil {
		return e
	}
	dst, e := WindowsPath(to)
	if e != nil {
		return e
	}
	a, e := windows.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	b, e := windows.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	return windows.MoveFile(a, b)
}
