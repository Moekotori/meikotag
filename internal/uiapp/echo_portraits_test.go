package uiapp

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/echo"
)

type portraitFixture struct{ onlineClient }

func (portraitFixture) ArtistPortrait(_ context.Context, name string) ([]byte, error) {
	if name != "Band" {
		return nil, nil
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 96, 80)))
	return buf.Bytes(), err
}

func TestEchoPortraitPicker(t *testing.T) {
	testPortraitAction(t, false)
}

func TestEchoPortraitHome(t *testing.T) {
	testPortraitAction(t, true)
}

func TestEchoPortraitMainPage(t *testing.T) {
	isolatedEchoRoot(t)
	t.Setenv("ECHO_GPUI_DB", "")
	t.Setenv("ECHO_GPUI_PROFILE_ROOT", "")
	a, tt := newTestView(t)
	eventually(t, tt, func() bool { return tt.HasText("未找到本机曲库") })
	clickControl(t, tt, "补全艺人头像")
	eventually(t, tt, func() bool { return a.openEcho.Peek() && tt.HasText("请点「浏览」") })
	clickControl(t, tt, "取消")
	file := tempWave(t)
	a.c.Post(func() { a.importPaths([]string{file}) })
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() })
	for _, size := range [][2]float32{{2560, 1440}, {990, 640}} {
		tt.Resize(size[0], size[1])
		tt.Advance(time.Second)
		key := "echo-main"
		if size[0] < 1160 {
			key += "-compact"
			if !tt.HasExactText("补全头像") {
				t.Fatal("missing compact portrait label")
			}
		}
		captureWorkbench(t, tt, key)
		clickControl(t, tt, "补全艺人头像")
		eventually(t, tt, func() bool { return a.openEcho.Peek() && tt.HasText("头像优先") })
		clickControl(t, tt, "取消")
	}
}

func testPortraitAction(t *testing.T, home bool) {
	isolatedEchoRoot(t)
	dir := t.TempDir()
	src := echo.Source{Name: "ECHO Steam · 本地音乐", Path: filepath.Join(dir, "library.sqlite")}
	t.Setenv("ECHO_GPUI_DB", src.Path)
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`PRAGMA application_id=0x4543484f;
 CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER);
 CREATE TABLE artists(artist_key TEXT PRIMARY KEY,id TEXT,title TEXT,item_count INTEGER);
 CREATE TABLE local_artist_credits(track_id INTEGER,artist_key TEXT,track_credit INTEGER,primary_credit INTEGER);
 INSERT INTO tracks(id,path) VALUES(1,?);
 INSERT INTO artists VALUES('a','id','Band',1);
 INSERT INTO local_artist_credits VALUES(1,'a',1,1)`, tempWave(t)); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t)
	tt.Resize(2560, 1440)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	a.c.Post(func() {
		a.online = portraitFixture{a.online}
		if !home {
			a.openEchoFrom(src)
		}
	})
	if home {
		eventually(t, tt, func() bool { return tt.HasText("补全艺人头像") })
		tt.Advance(time.Second)
	} else {
		eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
		tt.Advance(time.Second)
		captureWorkbench(t, tt, "echo-portraits")
		if !tt.HasText("头像优先") {
			t.Fatal("missing display hint")
		}
	}
	clickControl(t, tt, "补全艺人头像")
	if a.prompt.Peek() != nil || a.openEcho.Peek() {
		t.Fatal("unexpected extra step")
	}
	eventually(t, tt, func() bool { return !a.scanning.Peek() && a.prompt.Peek() == nil })
	paths, err := filepath.Glob(filepath.Join(dir, "library.artist-artwork", "*.png"))
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	b, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 80 || cfg.Height != 80 {
		t.Fatal(cfg, err)
	}
}
