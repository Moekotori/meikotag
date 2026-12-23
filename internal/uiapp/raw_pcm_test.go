package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/media"
)

func TestRawPCMFileControls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "试音.s24be")
	if e := os.WriteFile(path, make([]byte, 48000), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, path)
	tt.Resize(2560, 1440)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.loading.Peek() })
	if a.current.Peek().record.Format != media.RawPCM {
		t.Fatal("wrong format")
	}
	if e := tt.Click("文件"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	for _, label := range []string{"裸 PCM 试听", "采样格式", "采样率 · Hz", "声道布局", "按后缀 · S24BE"} {
		if !tt.HasText(label) {
			t.Fatal(label, tt.Texts())
		}
	}
	if e := tt.Click("按后缀 · S24BE"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if e := tt.Click("S16LE"); e != nil {
		t.Fatal(e, tt.Texts())
	}
	tt.Advance(time.Second)
	if got := a.current.Peek().patch.Tags.First("PCM_FORMAT"); got != "S16LE" {
		t.Fatal(got)
	}
}
