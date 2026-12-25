package echo

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func portraitFixture(t *testing.T) (Source, *sql.DB, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	src := Source{Path: filepath.Join(dir, "library.sqlite")}
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	path := filepath.Join(dir, "one.flac")
	if err = os.WriteFile(path, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`PRAGMA application_id=0x4543484f;
 CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER,scan_game TEXT);
 CREATE TABLE artists(artist_key TEXT PRIMARY KEY,id TEXT UNIQUE,title TEXT,item_count INTEGER);
 CREATE TABLE local_artist_credits(track_id INTEGER,artist_key TEXT,track_credit INTEGER,primary_credit INTEGER,PRIMARY KEY(track_id,artist_key)) WITHOUT ROWID;
 CREATE TABLE liked_tracks(track_id INTEGER);
 INSERT INTO liked_tracks VALUES(1),(2),(3);
 INSERT INTO tracks(id,path,file_size,modified_ms,scan_game) VALUES(1,?,?,?,NULL),(2,?,0,0,NULL),(3,?,0,0,'osu'),(4,?,0,0,NULL);
 INSERT INTO artists VALUES('a','A & B','Band',2),('b','2','Guest',1),('c','3','Other',2);
 INSERT INTO local_artist_credits VALUES(1,'a',1,0),(1,'b',0,1),(2,'a',1,0),(3,'c',1,1),(4,'c',1,1);`,
		path, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli(), filepath.Join(dir, "two.flac"), filepath.Join(dir, "three.flac"), filepath.Join(dir, "four.flac"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	return src, db, filepath.Join(dir, "library.artist-artwork"), buf.Bytes()
}

func TestPortraitScope(t *testing.T) {
	src, _, root, data := portraitFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "workshop"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "workshop", portraitStem("album-artist:Guest")+".jpg"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	lookup := func(ctx context.Context, name string) ([]byte, error) {
		calls.Add(1)
		if name != "Band" {
			t.Error(name)
		}
		return data, nil
	}
	scope := Scope{Kind: "liked"}
	p, err := FillPortraits(t.Context(), src, scope, nil, lookup, nil)
	if err != nil || p.Saved != 1 || p.Seen != 2 || p.Existing != 1 {
		t.Fatal(p, err)
	}
	// Exact filename from echo_library::artist_artwork::path(Local,"A & B").
	b, err := os.ReadFile(filepath.Join(root, "528d56da673af562bcde606be78fd7150e167dff01ed9c4c9edfc89605a7ba43.png"))
	if err != nil || !bytes.Equal(b, data) {
		t.Fatal(err)
	}
	p, err = FillPortraits(t.Context(), src, scope, nil, lookup, nil)
	if err != nil || calls.Load() != 1 || p.Existing != 2 {
		t.Fatal(p, err, calls.Load())
	}
	paths := func(yield func(string, error) bool) { yield(filepath.Join(filepath.Dir(src.Path), "one.flac"), nil) }
	p, err = FillPortraits(t.Context(), src, Scope{Kind: "all"}, paths, lookup, nil)
	if err != nil || p.Seen != 2 || p.Existing != 2 || calls.Load() != 1 {
		t.Fatal(p, err, calls.Load())
	}
}

func TestPortraitConcurrentLookup(t *testing.T) {
	src, _, _, data := portraitFixture(t)
	var active atomic.Int32
	ready := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	lookup := func(ctx context.Context, name string) ([]byte, error) {
		if active.Add(1) == 2 {
			close(ready)
		}
		select {
		case <-ready:
			return data, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	p, err := FillPortraits(ctx, src, Scope{Kind: "liked"}, nil, lookup, nil)
	if err != nil || p.Saved != 2 {
		t.Fatal(p, err)
	}
}

func TestPortraitPageBoundary(t *testing.T) {
	src, db, _, _ := portraitFixture(t)
	_, err := db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<129)
	INSERT INTO artists SELECT 'guest'||n,'id'||n,'Guest '||n,1 FROM seq;
	INSERT INTO local_artist_credits SELECT 1,artist_key,1,0 FROM artists WHERE artist_key LIKE 'guest%';`)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(context.Context, string) ([]byte, error) { return nil, nil }
	p, err := FillPortraits(t.Context(), src, Scope{Kind: "liked"}, nil, lookup, nil)
	if err != nil || p.Seen != 131 || p.Unmatched != 131 {
		t.Fatal(p, err)
	}
}

func TestPortraitConflict(t *testing.T) {
	for _, kind := range []string{"cancel", "rename", "manual"} {
		t.Run(kind, func(t *testing.T) {
			src, db, root, data := portraitFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			path := filepath.Join(root, portraitStem("A & B")+".png")
			lookup := func(ctx context.Context, name string) ([]byte, error) {
				if name != "Band" {
					return nil, nil
				}
				switch kind {
				case "cancel":
					cancel()
				case "rename":
					if _, err := db.Exec("UPDATE artists SET title='Changed' WHERE artist_key='a'"); err != nil {
						t.Error(err)
					}
				case "manual":
					if err := os.Mkdir(root, 0755); err != nil {
						t.Error(err)
					}
					if err := os.WriteFile(path, []byte("manual"), 0600); err != nil {
						t.Error(err)
					}
				}
				return data, nil
			}
			p, err := FillPortraits(ctx, src, Scope{Kind: "all"}, nil, lookup, nil)
			if p.Saved != 0 {
				t.Fatal(p)
			}
			b, e := os.ReadFile(path)
			if kind == "manual" {
				if err != nil || p.Existing != 1 || string(b) != "manual" {
					t.Fatal(p, err, e)
				}
			} else if err == nil || !errors.Is(e, os.ErrNotExist) || kind == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err, e)
			}
			if entries, _ := os.ReadDir(root); len(entries) != p.Existing {
				t.Fatal(entries)
			}
		})
	}
}
