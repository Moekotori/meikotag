// Package decoderpath locates local helper programs only when requested.
// Media paths and metadata never participate in executable selection.
package decoderpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func program(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
func installed(path string) bool {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0)
}
func beside(name string) string {
	p, e := os.Executable()
	if e != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(p), name)
}
func search(name string) string {
	p, e := exec.LookPath(name)
	if e == nil && installed(p) {
		return p
	}
	// Finder launches GUI applications with a minimal PATH.
	if runtime.GOOS == "darwin" {
		for _, base := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"} {
			if path := filepath.Join(base, name); installed(path) {
				return path
			}
		}
	}
	return ""
}

// FFmpeg retains explicit ECHO overrides for analysis. For preview the
// portable copy and the user's PATH remain ahead of the Steam fallback.
func FFmpeg(analysis bool) string {
	name := program("ffmpeg")
	if !analysis {
		if p := beside(name); installed(p) {
			return p
		}
		if p := search(name); p != "" {
			return p
		}
	}
	for _, p := range []string{os.Getenv("ECHO_GPUI_FFMPEG"), filepath.Join(os.Getenv("ECHO_GPUI_SCAN_RUNTIME"), "tools", name), beside(filepath.Join("echo-scan-runtime", "tools", name)), beside(name)} {
		if installed(p) {
			return p
		}
	}
	if p := steamDecoder(); p != "" {
		return p
	}
	if analysis {
		return search(name)
	}
	return ""
}

func auxiliary(subdir, exe string) string {
	name := program(exe)
	for _, p := range []string{beside(filepath.Join(subdir, name)), beside(name)} {
		if installed(p) {
			return p
		}
	}
	return search(name)
}

func VGMStream() string { return auxiliary("vgmstream", "vgmstream-cli") }
func ZXTune() string    { return auxiliary("zxtune", "zxtune123") }
func OptimFROG() string { return auxiliary("optimfrog", "ofr") }
func Dictation() string { return auxiliary("dss", "meiko-dss") }

func LibreMPEG() string { return auxiliary("librempeg", "librempeg") }

func LosslessAudio() string { return auxiliary("la", "la") }
func SNSF() string          { return auxiliary("snsf", "meiko-snsf") }
func QSF() string           { return auxiliary("qsf", "meiko-qsf") }
