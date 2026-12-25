package echo

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestEchoAlbums(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := Source{Path: filepath.Join(dir, "library.sqlite")}
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`PRAGMA application_id=0x4543484f;
	CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER,
		scan_game TEXT,cue_file TEXT,library_hidden INTEGER);
	CREATE TABLE remote_tracks(track_id INTEGER PRIMARY KEY);
	INSERT INTO remote_tracks VALUES(3);`); err != nil {
		t.Fatal(err)
	}
	old, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = old.Albums(ctx, "", 0); !errors.Is(err, errAlbumIndex) {
		t.Fatal(err)
	}
	old.Close()
	if _, err = db.Exec(`CREATE TABLE albums(id TEXT PRIMARY KEY,title TEXT,artist TEXT,item_count INTEGER,title_key TEXT,artist_key TEXT);
	CREATE TABLE local_album_tracks(track_id INTEGER PRIMARY KEY,album_id TEXT);
	INSERT INTO albums VALUES ('a/1','雨%_','Miko',5,'a',NULL),('a/2','雨%_','Miko',1,'a',NULL);
	INSERT INTO local_album_tracks VALUES(1,'a/1'),(2,'a/2'),(3,'a/1'),(4,'a/1'),(5,'a/1'),(6,'a/1');
	WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM seq WHERE n<?)
	INSERT INTO albums SELECT 'other'||n,'B','other',1,NULL,NULL FROM seq`, AlbumPageSize); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "one.flac")
	if _, err = db.Exec(`INSERT INTO tracks(id,path,album,scan_game,cue_file,library_hidden) VALUES
	(1,?,'原始标签',NULL,NULL,0),(2,?,'雨%_',NULL,NULL,0),(3,?,'雨%_',NULL,NULL,0),
	(4,?,'雨%_','osu',NULL,0),(5,?,'雨%_',NULL,'x.cue',0),(6,?,'雨%_',NULL,NULL,1)`,
		path, filepath.Join(dir, "two.flac"), path, path, path, path); err != nil {
		t.Fatal(err)
	}
	c, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, q := range []string{" mIKO ", "%_", "雨"} {
		rows, total, err := c.Albums(ctx, q, 0)
		if err != nil || total != 2 || len(rows) != 2 || rows[0].ID != "a/1" || rows[1].ID != "a/2" || rows[0].Tracks != 5 || rows[0].Local != 1 || rows[0].ExamplePath != path {
			t.Fatal(q, total, rows, err)
		}
	}
	rows, total, err := c.Albums(ctx, "", 1)
	if err != nil || total != AlbumPageSize+2 || len(rows) != 2 || rows[0].Title != "B" {
		t.Fatal(total, rows, err)
	}
	stats, err := c.Stream(ctx, Scope{Kind: "album", Key: "a/1"}, func(item Item) error {
		if item.Ref.ID != "1" || item.Summary.Album != "原始标签" {
			t.Fatal(item)
		}
		return nil
	})
	if err != nil || stats != (Stats{Seen: 5, Local: 1, Remote: 1, Game: 1, Hidden: 1, Cue: 1}) {
		t.Fatal(stats, err)
	}
	if _, err = c.Stream(ctx, Scope{Kind: "album"}, nil); !errors.Is(err, errAlbumIndex) {
		t.Fatal(err)
	}
}
