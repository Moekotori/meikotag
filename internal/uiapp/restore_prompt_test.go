package uiapp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

func TestRestoreTarget(t *testing.T) {
	a := &App{prompt: ui.NewSignal[*question](nil)}
	for _, tc := range []struct {
		path string
		side bool
	}{{"a.dsf", true}, {"a.dsf", false}, {"a.dsd", true}, {"a.iso", true}, {"a.wav", false}} {
		file := filepath.Join("folder", tc.path)
		target := file
		if tc.side {
			target = media.TagPath(file)
		}
		rec := media.Receipt{Path: file, Backup: filepath.Join("folder", media.BackupFolder, filepath.Base(target)+".bak")}
		a.confirmRestore(1, rec)
		if text := a.prompt.Peek().detail; strings.Contains(text, "独立标签") != tc.side || strings.Contains(text, "移除") != tc.side || strings.Contains(text, "完整音频") == tc.side {
			t.Fatal(rec, text)
		}
	}
}
