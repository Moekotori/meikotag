package uiapp

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/match"
	"meikotag/internal/update"
)

func TestAboutEchoVisibility(t *testing.T) {
	db, err := library.Open(filepath.Join(t.TempDir(), "about.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db, nil)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.SetScale(1.6)
	defer tt.Close()
	eventually(t, tt, func() bool { return tt.HasText("ECHO 曲库") })
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(name, err, tt.Texts())
		}
		tt.Advance(time.Second)
	}
	click("使用指南")
	click("关于 MeikoTag")
	if !tt.HasText("Moekotori") || !tt.HasText("ECHO 音乐播放器") || !tt.HasText("检查更新") {
		t.Fatal(tt.Texts())
	}
	if !a.updates.auto.Peek() || a.updates.autoInstall.Peek() != update.CanInstall {
		t.Fatal("fresh install must check and install stable updates")
	}
	label := "浏览器下载"
	if update.CanInstall {
		click("自动下载并安装，下次启动生效")
		label = "下载并安装"
	} else if tt.HasText("更新下载源") || tt.HasText("自动下载并安装，下次启动生效") {
		t.Fatal(tt.Texts())
	}
	a.c.Post(func() { a.updates.release.Set(&update.Release{Version: "0.2.0"}) })
	tt.Frame()
	if !tt.HasText(label) {
		t.Fatal(tt.Texts())
	}
	click("启动时自动检查更新")
	click("关闭")
	click("偏好设置")
	click("屏蔽 ECHO 相关内容")
	click("关于 MeikoTag")
	if !tt.HasText("Moekotori") || tt.HasText("ECHO 音乐播放器") || tt.HasText("ECHO 曲库") {
		t.Fatal(tt.Texts())
	}
	click("返回偏好设置")
	click("完成")
	if tt.HasText("ECHO 曲库") || tt.HasText("分析 ECHO 全库") || !tt.HasText("打开音乐") {
		t.Fatal(tt.Texts())
	}
	a.prefs.writes.Wait()
	again := New(db, nil)
	defer again.close()
	if !again.hideEcho.Peek() || again.updates.auto.Peek() || again.updates.autoInstall.Peek() {
		t.Fatal("settings lost")
	}
	click("偏好设置")
	click("屏蔽 ECHO 相关内容")
	click("完成")
	if !tt.HasText("ECHO 曲库") {
		t.Fatal(tt.Texts())
	}
}

func TestWorkshopUpdates(t *testing.T) {
	db, err := library.Open(filepath.Join(t.TempDir(), "workshop.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(db, nil)
	a.updates.workshop = true
	tt := ui.NewTester(a.View, 1420, 888)
	defer tt.Close()
	eventually(t, tt, func() bool { return tt.HasText("偏好设置") })
	a.checkUpdate(true)
	a.checkUpdate(false)
	a.updates.release.Set(&update.Release{Version: "9.0.0"})
	a.installUpdate()
	if a.updates.checked || a.updates.phase.Peek() != updateIdle || !a.updates.auto.Peek() || a.updates.autoInstall.Peek() != update.CanInstall {
		t.Fatal("workshop build started a GitHub update or changed portable preferences")
	}
	for _, entry := range []string{"偏好设置", "关于 MeikoTag"} {
		if err := tt.Click(entry); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !tt.HasText(workshopUpdateNotice) || tt.HasText("更新下载源") || tt.HasText("下载并安装") {
			t.Fatal(tt.Texts())
		}
	}
}

func TestEchoVisibilityWhileEditing(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	e := a.current.Peek()
	a.c.Post(func() {
		a.set(e, "TITLE", []string{"草稿"})
		e.echo = []echo.Detail{{Name: "测试源库"}}
		e.version.Update(inc)
		a.tab.Set("echo")
	})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("测试源库") {
		t.Fatal(tt.Texts())
	}
	for _, label := range []string{"偏好设置", "屏蔽 ECHO 相关内容", "完成"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Advance(time.Second)
	}
	if tt.HasText("ECHO") || tt.HasText("ECHO 曲库") || a.tab.Peek() != "tags" || len(e.echo) != 0 || e.track().Title != "草稿" || a.current.Peek() != e {
		t.Fatal(tt.Texts())
	}
	a.c.Post(func() { a.batchMatch(match.All) })
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("同名歌词") || tt.HasText("ECHO 曲库") {
		t.Fatal(tt.Texts())
	}
}

func TestUpdateCard(t *testing.T) {
	a, tt := newTestView(t, tempWave(t))
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Resize(1600, 900)
	u := a.updates
	a.c.Post(func() {
		u.release.Set(&update.Release{Version: "0.5.0", Highlights: []string{
			"按专辑浏览 ECHO 曲库，补全缺失的艺人头像",
			"无需导入歌曲，即可分析全库 BPM 和响度",
			"在歌词页直接预览草稿，随时返回编辑",
		}})
		u.message.Set("")
		a.updateToast("MeikoTag v0.5.0 已发布", "查看本次改进和下载选项")
	})
	tt.Advance(time.Second)
	if !tt.HasText("新版 v0.5.0") {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "update-badge")
	clickControl(t, tt, "查看版本更新")
	if !tt.HasText("发现新版本") || !tt.HasText("在歌词页直接预览草稿，随时返回编辑") {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "update-card")
	if !update.CanInstall {
		return
	}
	a.c.Post(func() { u.phase.Set(installing); u.progress.Set(64) })
	tt.Advance(time.Second)
	if !tt.HasText("下载中 64%") || !tt.HasText("取消") {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "update-progress")
	a.c.Post(func() { u.progress.Set(100) })
	tt.Frame()
	if !tt.HasText("校验并安装中") {
		t.Fatal(tt.Texts())
	}
	a.c.Post(func() { u.phase.Set(installed) })
	tt.Advance(time.Second)
	if !tt.HasText("立即重启") || !tt.HasText("下次启动生效，可以继续编辑。") {
		t.Fatal(tt.Texts())
	}
	captureTagReview(t, tt, "update-ready")
}
