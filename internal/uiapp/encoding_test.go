package uiapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/charset"
)

func TestLegacyLyricMenus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "旧歌词.lrc")
	raw, e := charset.Codec("EUC-KR").NewEncoder().String("[00:00.000]안녕하세요")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, path)
	tt.Resize(2560, 1440)
	eventually(t, tt, func() bool { return a.studio.Peek() != nil && tt.HasText("旧歌词.lrc") })
	d := a.studio.Peek()
	if d.file.encoding != "EUC-KR" || d.selected().Text != "안녕하세요" {
		t.Fatal(d.file.encoding, d.selected())
	}
	if e = tt.Click("导入"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	for _, label := range []string{"按编码导入原文", "中文、日文与韩文"} {
		if e = tt.Hover(label); e != nil {
			t.Fatal(label, e)
		}
		tt.Advance(time.Second)
	}
	for _, name := range []string{"GBK", "Big5", "EUC-KR", "Shift JIS", "HZ-GB-2312", "ISO-2022-JP"} {
		if !tt.HasText(name) {
			t.Fatal("missing", name)
		}
	}
}
