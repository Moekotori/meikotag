package uiapp

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func reviewOpen(t *testing.T, path string) *library.Store {
	t.Helper()
	db, err := library.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
func reviewIndex(t *testing.T, db *library.Store, path string) media.Record {
	t.Helper()
	_, r, err := db.OpenForEdit(t.Context(), []string{path}, nil)
	if err != nil || r == nil {
		t.Fatal(err)
	}
	return *r
}
func reviewDraft(t *testing.T, db *library.Store, r media.Record, title string) {
	t.Helper()
	ch := library.TableChange{ID: r.ID, Stamp: r.Stamp, Revision: r.Revision, Patch: media.Patch{Tags: media.Tags{"TITLE": {title}}}}
	if err := db.StoreEdits(map[int64]library.TableChange{r.ID: ch}, nil); err != nil {
		t.Fatal(err)
	}
}
func TestReviewResumeReplacement(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.sqlite")
	db := reviewOpen(t, dbPath)
	path := tempWave(t)
	r := reviewIndex(t, db, path)
	j := job{batchPanel: batchPanel{targets: sliceSet([]int64{r.ID})}, values: media.Tags{"ALBUM": {"album from old batch"}}, backup: true}
	// A queued but unprocessed item. Exit and reopen after stopping.
	_, err := db.PrepareBatch(t.Context(), 1, j.targets.ids, j.encodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db = reviewOpen(t, dbPath)
	replacement := tempWave(t)
	bytes2, err := os.ReadFile(replacement)
	if err != nil {
		t.Fatal(err)
	}
	bytes2[50] = 99
	if err = os.WriteFile(replacement, bytes2, 0600); err != nil {
		t.Fatal(err)
	}
	other, err := media.Read(replacement)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = media.Save(t.Context(), other, media.Patch{Tags: media.Tags{"TITLE": {"Different recording"}, "ALBUM": {"New album"}}}, false); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	now := reviewIndex(t, db, path)
	if now.Stamp == r.Stamp || now.ID != r.ID || now.Album != "New album" {
		t.Fatal("replacement was not indexed", r.Summary, now.Summary)
	}
	report, err := db.LastBatch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var opt jobOptions
	if err = json.Unmarshal([]byte(report.Options), &opt); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: t.Context(), db: db}
	got := a.execute(t.Context(), opt.resume(report, false, true, false, 1), func(string) {}, func(int64) {})
	disk, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("same ID=%d, file identity changed=%v, stamp changed=%v, saved=%d failed=%d skipped=%d", now.ID, now.FileKey != r.FileKey, now.Stamp != r.Stamp, got.Written, got.Failed, got.Skipped)
	if disk.Album != "New album" || got.Written != 0 || got.Skipped != 1 {
		t.Errorf("resumed old job changed %q album to %q", disk.Title, disk.Album)
	}
}

func TestReviewDiscardOtherWindow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.sqlite")
	a, b := reviewOpen(t, dbPath), reviewOpen(t, dbPath)
	r1, r2 := reviewIndex(t, a, tempWave(t)), reviewIndex(t, a, tempWave(t))
	window := New(a, nil)
	defer window.shutdown()
	tt := ui.NewTester(window.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool {
		return window.current.Peek() != nil && window.current.Peek().record.ID == r1.ID && !window.querying.Peek()
	})
	window.apply(window.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"from A"}}})
	if err := window.journal.flush(); err != nil {
		t.Fatal(err)
	}
	// B has a separate connection and edits an unrelated song after A opened.
	reviewDraft(t, b, r2, "from B")
	if err := b.StoreEdits(nil, &library.Recovery{TrackID: r2.ID, Path: r2.Path, Revision: r2.Revision, Data: []byte("other workbench")}); err != nil {
		t.Fatal(err)
	}
	ids, err := b.DraftIDs()
	if err != nil || len(ids) != 2 {
		t.Fatal(err, ids)
	}
	window.quit.Set(true)
	tt.Frame()
	if err = tt.Click("放弃并退出"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return window.allowClose && !window.writing.Peek() })
	ids, err = b.DraftIDs()
	if err != nil {
		t.Fatal(err)
	}
	sheet, _, err := b.RecoveryHint()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids, r2.ID) || !sheet {
		t.Errorf("A discarded its edits, B's unrelated draft still present=%v, B's recovery still present=%v", slices.Contains(ids, r2.ID), sheet)
	}
}

func TestReviewBatchDraftFromOtherWindow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.sqlite")
	a, b := reviewOpen(t, dbPath), reviewOpen(t, dbPath)
	r := reviewIndex(t, a, tempWave(t))
	reviewDraft(t, a, r, "approved in A")
	app := New(a, nil)
	defer app.shutdown()
	tt := ui.NewTester(app.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool {
		return app.current.Peek() != nil && app.current.Peek().patch.Tags.First("TITLE") == "approved in A" && !app.querying.Peek()
	})
	app.saveAll()
	tt.Frame()
	if app.batch.Peek() == nil {
		t.Fatal("save all not open")
	}
	reviewDraft(t, b, r, "unapproved in B")
	if app.current.Peek().patch.Tags.First("TITLE") != "approved in A" {
		t.Fatal("unexpected editor refresh")
	}
	if err := tt.Click("保存全部 1 首"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return !app.writing.Peek() && app.report.Peek() != nil })
	got := app.report.Peek()
	disk, err := media.Read(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	if disk.Title != "" || got.Written != 0 {
		t.Errorf("A's batch saved B's unseen draft %q instead of refusing a conflict, saved=%d failed=%d", disk.Title, got.Written, got.Failed)
	}
}

func TestReviewHiddenSaveAll(t *testing.T) {
	game, normal := tempWave(t), tempWave(t)
	for _, v := range []struct {
		from *string
		to   string
	}{{&game, "谱面音频.wav"}, {&normal, "普通歌曲.wav"}} {
		name := filepath.Join(filepath.Dir(*v.from), v.to)
		if e := os.Rename(*v.from, name); e != nil {
			t.Fatal(e)
		}
		*v.from = name
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(game), "song.sm"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, normal)
	tt.Resize(1600, 900)
	tt.SetScale(1.6)
	defer a.shutdown()
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	id := a.active.Peek()
	a.importPaths([]string{game})
	eventually(t, tt, func() bool {
		return a.current.Peek() != nil && a.current.Peek().lyricsOnly && a.ids.Peek().Len() == 2 && !a.scanning.Peek()
	})
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"LYRICS": {"[00:01.00]draft text"}}})
	a.active.Set(id)
	eventually(t, tt, func() bool {
		return a.ids.Peek().Len() == 1 && a.current.Peek() != nil && a.current.Peek().record.Path == normal && len(a.hiddenDrafts) == 1 && !a.querying.Peek()
	})
	a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"TITLE": {"普通歌曲（待保存）"}}})
	visible := ui.Untrack(func() int { return a.navCount("dirty") })
	a.saveAll()
	tt.Frame()
	if a.batch.Peek() == nil {
		t.Fatal("batch panel missing")
	}
	n := a.batch.Peek().targets.n
	if !textSeen(tt, "1 首音游歌曲已隐藏，本次不会写入") {
		t.Fatal("the confirmation did not explain the excluded draft")
	}
	captureWorkbench(t, tt, "hidden-draft-confirmation")
	if err := tt.Click("保存全部 1 首"); err != nil {
		t.Fatal(err)
	}
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.batch.Peek() == nil })
	report, err := a.db.LastBatch(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	disk, err := media.Read(game)
	if err != nil {
		t.Fatal(err)
	}
	normalRecord, err := media.Read(normal)
	if err != nil || normalRecord.Title != "普通歌曲（待保存）" {
		t.Fatal("visible draft not saved", err)
	}
	if disk.HasLyrics || visible != 1 || n != 1 || report.Written != 1 || a.dirty.PeekLen() != 1 {
		t.Errorf("sidebar showed %d dirty, dialog counted %d, actually wrote %d including hidden song", visible, n, report.Written)
	}
}

func TestReviewSidecarCached(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.raw")
	if err := os.WriteFile(path, bytes.Repeat([]byte{192, 0, 0, 64, 0, 0}, 800), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	r.ID = 9
	r, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"before"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"after"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readSelectedTrack(next.Summary, &r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != next.Revision {
		t.Errorf("sidecar changed, cached title %q displayed while current title is %q, unchanged audio stamp=%v", got.Title, next.Title, r.Stamp == next.Stamp)
	}
}

func reviewEcho(t *testing.T, source, path, game string) {
	t.Helper()
	db, err := sql.Open("sqlite3", source)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec("PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT UNIQUE,title TEXT,artist TEXT,album TEXT,duration REAL,file_size INTEGER,modified_ms INTEGER,scan_game TEXT); CREATE TABLE track_tag_writes(path BLOB)")
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms,scan_game) VALUES(1,?,?,?,?)", path, fi.Size(), fi.ModTime().Round(time.Millisecond).UnixMilli(), game)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReviewEchoGameOnlyInCatalog(t *testing.T) {
	root := t.TempDir()
	path, source := tempWave(t), filepath.Join(root, "echo.sqlite")
	reviewEcho(t, source, path, "osu")
	db := reviewOpen(t, filepath.Join(root, "index.sqlite"))
	out, err := os.CreateTemp(root, "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	app := New(db, []string{path})
	defer app.shutdown()
	app.online = rhythmClient{}
	app.CompleteEchoRequest(nil, out, source)
	tt := ui.NewTester(app.View, 1490, 948)
	defer tt.Close()
	eventually(t, tt, func() bool { return app.echoSaves.answered && app.current.Peek() != nil })
	r := app.current.Peek().record
	if e := db.CheckCompletion(t.Context(), r.Summary, nil); !errors.Is(e, media.ErrRhythmGame) {
		t.Fatal("fixture not classified as game", e)
	}
	if !app.current.Peek().lyricsOnly {
		eventually(t, tt, func() bool { return app.popMatch.Peek() == nil && tt.HasText(media.ErrRhythmGame.Error()) })
		reply, _ := os.ReadFile(out.Name())
		result, e := db.Query(t.Context(), library.Query{})
		if e != nil {
			t.Fatal(e)
		}
		t.Errorf("host received %q, lyricsOnly=false, prompt closed with %q, regular library rows=%d", strings.TrimSpace(string(reply)), media.ErrRhythmGame.Error(), result.IDs.Len())
	}
}

func TestReviewEchoReusedID(t *testing.T) {
	root := t.TempDir()
	first, source := tempWave(t), filepath.Join(root, "echo.sqlite")
	reviewEcho(t, source, first, "")
	db := reviewOpen(t, filepath.Join(root, "index.sqlite"))
	ids, _, _, err := db.OpenEchoRequest(t.Context(), source, []string{first}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Remove(t.Context(), ids.All()); err != nil {
		t.Fatal(err)
	}
	_, r, err := db.OpenForEdit(t.Context(), []string{tempWave(t)}, nil)
	if err != nil || r == nil {
		t.Fatal(err)
	}
	if err = db.CheckEcho(t.Context(), r.ID, r.Path); err != nil {
		t.Errorf("different file reused id=%d (former id=%d), blocked by previous session link: %v", r.ID, ids.At(0), err)
	}
}
