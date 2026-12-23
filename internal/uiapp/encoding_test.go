package uiapp

import (
	"os"
	"path/filepath"
	"strings"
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

func TestAmbiguousLyricSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "choices.lrc")
	if err := os.WriteFile(path, []byte("[ar:"+strings.Repeat("Header ", 20)+"]\n[00:01.00]\xb8\xa1\xbf\xe4"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := companionTracks(t.Context(), []string{path}); err == nil {
		t.Fatal("accepted ambiguous file without review")
	}
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.prompt.Peek() != nil && tt.HasText("腹蹂") && tt.HasText("浮夸") })
	clickControl(t, tt, "Big5")
	eventually(t, tt, func() bool { return a.studio.Peek() != nil })
	d := a.studio.Peek()
	if d.file.encoding != "Big5" || d.selected().Text != "腹蹂" {
		t.Fatal(d.file.encoding, d.selected())
	}
}
