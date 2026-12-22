package lyrics

import (
	"context"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// A single prefix search avoids one network round-trip per extension on SMB,
// and does not enumerate the rest of a large music folder.
func FindSidecars(ctx context.Context, path string) []string {
	if ctx.Err() != nil {
		return nil
	}
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	pattern := stem + ".*"
	if len(pattern) > 230 && !strings.HasPrefix(pattern, `\\?\`) && filepath.IsAbs(pattern) {
		if strings.HasPrefix(pattern, `\\`) {
			pattern = `\\?\UNC\` + pattern[2:]
		} else {
			pattern = `\\?\` + pattern
		}
	}
	ptr, err := windows.UTF16PtrFromString(pattern)
	if err != nil {
		return nil
	}
	var data windows.Win32finddata
	h, err := windows.FindFirstFile(ptr, &data)
	if err != nil {
		return nil
	}
	defer windows.FindClose(h)
	found := make(map[string]string)
	prefix := strings.ToLower(filepath.Base(stem)) + "."
	for ctx.Err() == nil {
		name := windows.UTF16ToString(data.FileName[:])
		if ext, ok := strings.CutPrefix(strings.ToLower(name), prefix); ok && data.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) == 0 {
			found[ext] = name
		}
		if windows.FindNextFile(h, &data) != nil {
			break
		}
	}
	var files []string
	for _, suffix := range sidecarExtensions {
		if base := found[suffix]; base != "" {
			files = append(files, filepath.Join(filepath.Dir(path), base))
		}
	}
	return files
}
