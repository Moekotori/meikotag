package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// A portable installation has no installer. Record only the current binary,
// never the selected music files, in this user's local application data.
func registerEchoEditor() {
	root := os.Getenv("LOCALAPPDATA")
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(root) || !strings.EqualFold(filepath.Base(exe), "MeikoTag.exe") {
		return
	}
	dir := filepath.Join(root, "MeikoTag")
	name := filepath.Join(dir, "echo.path")
	data := "v1\n" + exe
	if old, err := os.ReadFile(name); err == nil && string(old) == data {
		return
	}
	if os.MkdirAll(dir, 0700) == nil {
		_ = os.WriteFile(name, []byte(data), 0600)
	}
}

func echoSelection(r io.Reader) ([]string, error) {
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	var paths []string
	if len(data) > limit || json.Unmarshal(data, &paths) != nil || len(paths) == 0 {
		return nil, errors.New("无法读取 ECHO 选曲，请重新选择")
	}
	return paths, nil
}
