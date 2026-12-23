package update

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Read the fixed resource without executing or loading the new program.
// Both version fields must agree with the three-component release tag.
func fileVersion(path string) string {
	// With the process's own path Windows may reuse the loaded image,
	// even after another instance has replaced the executable on disk.
	// Query the extended path so we see the file currently at that name.
	if filepath.IsAbs(path) && !strings.HasPrefix(path, `\\?\`) {
		if strings.HasPrefix(path, `\\`) {
			path = `\\?\UNC\` + path[2:]
		} else {
			path = `\\?\` + path
		}
	}
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 || size > 1<<20 {
		return ""
	}
	data := make([]byte, size)
	block := unsafe.Pointer(&data[0])
	if err := windows.GetFileVersionInfo(path, 0, size, block); err != nil {
		return ""
	}
	var info *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(block, "\\", unsafe.Pointer(&info), &n); err != nil || info == nil || uintptr(n) < unsafe.Sizeof(*info) {
		return ""
	}
	v := *info
	runtime.KeepAlive(data)
	if v.Signature != 0xfeef04bd || v.FileVersionMS != v.ProductVersionMS || v.FileVersionLS != v.ProductVersionLS || uint16(v.FileVersionLS) != 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.FileVersionMS>>16, uint16(v.FileVersionMS), v.FileVersionLS>>16)
}
