package uiapp

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
)

func TestEchoAlbumPicker(t *testing.T) {
	src := echo.Source{Name: "ECHO Steam · 本地音乐", Path: filepath.Join(t.TempDir(), "library.sqlite")}
	t.Setenv("ECHO_GPUI_DB", src.Path)
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`PRAGMA application_id=0x4543484f;
	CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER);
	CREATE TABLE albums(id TEXT PRIMARY KEY,title TEXT,artist TEXT,item_count INTEGER);
	CREATE TABLE local_album_tracks(track_id INTEGER PRIMARY KEY,album_id TEXT);
	INSERT INTO albums VALUES('a','Azure','十月',1),('b','Blue Hour','海岸线',1),('c','Clouds','春雨',1),
	('d','Dawn','北辰',1),('e','Evening','小舟',1),('f','Fog','星野',1);
	WITH RECURSIVE seq(n) AS (VALUES(7) UNION ALL SELECT n+1 FROM seq WHERE n<=?)
	INSERT INTO albums SELECT 'm'||n,'Night '||n,'月色',1 FROM seq;
	INSERT INTO local_album_tracks SELECT rowid,id FROM albums;
	INSERT INTO tracks(id,path,title,artist,album) SELECT rowid,'echo-remote:'||id,title,artist,title FROM albums;`, echo.AlbumPageSize); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE tracks SET path=? WHERE id=2", tempWave(t)); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t)
	tt.Resize(2560, 1440)
	eventually(t, tt, func() bool { return !a.loading.Peek() })
	a.c.Post(func() { a.openEchoFrom(src) })
	eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
	tt.Advance(time.Second)
	clickControl(t, tt, "专辑列表")
	eventually(t, tt, func() bool { return tt.HasText("51 张  ·  1 / 2") })
	tt.Advance(time.Second)
	checkDisabled := func(want bool) {
		t.Helper()
		for _, name := range []string{"导入到曲库", "分析并回传…"} {
			if b, ok := tt.AccessNamed(name); !ok || b.Disabled != want {
				t.Fatal(name, b)
			}
		}
	}
	selectRow := func(i int) {
		t.Helper()
		box, ok := tt.Find("ECHO 专辑列表")
		if !ok {
			t.Fatal("no album list")
		}
		tt.ClickAt(ui.Point{X: box.X + 130, Y: box.Y + float32(i*58+29)})
		tt.Frame()
	}
	checkDisabled(true)
	selectRow(0)
	checkDisabled(true)
	if !tt.HasText("这张专辑没有可导入的本地歌曲") {
		t.Fatal("missing explanation for unavailable album")
	}
	selectRow(1)
	checkDisabled(false)
	captureWorkbench(t, tt, "echo-albums")
	clickControl(t, tt, "下一页专辑")
	eventually(t, tt, func() bool { return tt.HasText("51 张  ·  2 / 2") })
	checkDisabled(true)
	tt.Resize(990, 640)
	tt.Advance(time.Second)
	clickControl(t, tt, "搜索 ECHO 专辑")
	tt.Type("海岸线")
	eventually(t, tt, func() bool { return tt.HasText("Blue Hour") && tt.HasText("1 张  ·  1 / 1") })
	tt.Advance(time.Second)
	selectRow(0)
	checkDisabled(false)
	if b, ok := tt.Find("导入到曲库"); !ok || b.Y+b.H > 640 {
		t.Fatal("clipped import", b)
	}
	clickControl(t, tt, "导入到曲库")
	eventually(t, tt, func() bool { return !a.scanning.Peek() && a.ids.Peek().Len() == 1 && a.current.Peek() != nil })
	refs, err := a.db.EchoRefs(t.Context(), a.current.Peek().record.ID)
	if err != nil || len(refs) != 1 || refs[0].ID != "2" {
		t.Fatal(refs, err)
	}
	a.c.Post(func() { a.openEchoFrom(src) })
	eventually(t, tt, func() bool { return tt.HasText("全部本地音乐") })
	tt.Advance(time.Second)
	clickControl(t, tt, "专辑列表")
	eventually(t, tt, func() bool { return tt.HasText("51 张  ·  1 / 2") })
	tt.Advance(time.Second)
	selectRow(1)
	checkDisabled(false)
	captureWorkbench(t, tt, "echo-albums-compact")
	clickControl(t, tt, "分析并回传…")
	if req := a.echoAnalysis.Peek(); req == nil || req.src != src || req.scope.Kind != "album" || req.scope.Key != "b" || req.ids != nil {
		t.Fatal("unexpected analysis scope", req)
	}
}
