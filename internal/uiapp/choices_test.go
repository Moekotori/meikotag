package uiapp

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/update"
)

func TestRememberToolChoicesOnExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.sqlite")
	open := func() (*App, *ui.Tester) {
		db, err := library.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		a := New(db, nil)
		tt := ui.NewTester(a.View, 1600, 900)
		eventually(t, tt, func() bool { return !a.loading.Peek() })
		return a, tt
	}
	a, tt := open()
	defer func() { tt.Close(); a.db.Close() }()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Advance(100 * time.Millisecond)
	}
	click("偏好设置")
	click("选择更新下载源")
	click("镜像 · gh-proxy.org")
	if a.updates.source.Peek() != update.ProxyOrg {
		t.Fatal("source not changed")
	}
	click("同时查询 QQ 音乐")
	click("完成")
	a.c.Post(func() {
		a.sort.Set("album")
		a.desc.Set(true)
		a.tab.Set("lyrics")
		a.batch.Set(&batchPanel{targets: sliceSet([]int64{1}), scope: match.All})
	})
	tt.Frame()
	tt.Advance(time.Second)
	click("仅歌词")
	click("跳过伴奏歌词")
	click("取消")
	a.c.Post(func() { a.organizer.Set(&organizer{mode: exportMode, ids: []int64{1}}) })
	tt.Frame()
	tt.Advance(time.Second)
	click("歌词导出格式")
	click("TTML")
	click("主封面")
	// Close before the delayed write and with the dialog still open.
	tt.Close()
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a, tt = open()
	if !a.qq.Peek() || a.updates.source.Peek() != update.ProxyOrg || a.sort.Peek() != "album" || !a.desc.Peek() || a.tab.Peek() != "lyrics" ||
		a.choices.BatchScope != match.OnlyLyrics || !a.work.config.SkipInstrumental || a.choices.ExportFormat != "TTML" || a.choices.ExportArt {
		t.Fatalf("lost preferences: %+v, source=%s, skip=%t", a.choices, a.updates.source.Peek(), a.work.config.SkipInstrumental)
	}
	click("偏好设置")
	click("选择更新下载源")
	click("自定义镜像")
	if err := tt.Focus("镜像前缀"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://mirror.example.com/files/")
	tt.Close()
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a, tt = open()

	if a.updates.source.Peek() != update.Custom || a.updates.mirror.Peek() != "https://mirror.example.com/files/" {
		t.Fatal("custom mirror lost on close")
	}
}
