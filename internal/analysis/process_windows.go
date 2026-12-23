package analysis

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

func configure(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// Only consult Steam's machine-wide install record. A catalog or music
// directory must never decide which executable we start.
func steamDecoder() string {
	const key = "SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\Steam App 5105090"
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, key, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		dir, _, err := k.GetStringValue("InstallLocation")
		k.Close()
		if err != nil || !filepath.IsAbs(dir) || strings.HasPrefix(filepath.ToSlash(dir), "//") {
			continue
		}
		if fi, e := os.Stat(filepath.Join(dir, "ECHO.exe")); e != nil || !fi.Mode().IsRegular() {
			continue
		}
		for _, path := range []string{filepath.Join(dir, "ffmpeg.exe"), filepath.Join(dir, "echo-scan-runtime", "tools", "ffmpeg.exe")} {
			if fi, e := os.Lstat(path); e == nil && fi.Mode().IsRegular() {
				return path
			}
		}
	}
	return ""
}
