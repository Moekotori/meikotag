package library

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

func testArchivePlan(t *testing.T, s *Store, dest string, move bool, targets ...ArchiveTarget) *ArchivePlan {
	t.Helper()
	p, e := s.PlanArchive(t.Context(), dest, "", targets, move)
	if e != nil {
		t.Fatal(e)
	}
	if !p.Ready() {
		t.Fatal(p.Rows)
	}
	return p
}
func TestArchiveCommit(t *testing.T) {
	for _, mode := range []string{"copy", "move"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			s := newStore(t)
			src, dest := t.TempDir(), t.TempDir()
			v := renameTrack(t, s, src, "a.wav", "new name.wav")
			out := filepath.Join(dest, "Album")
			to := filepath.Join(out, filepath.Base(v.To))
			track := ArchiveTarget{Track: v.Track, To: to}
			putRenameFile(t, filepath.Join(src, "a.zh.lrc"), "lyric")
			putRenameFile(t, filepath.Join(src, "folder.jpg"), "cover")
			putRenameFile(t, media.TagPath(v.Track.Path), "sidecar")
			putRenameFile(t, backupOf(v.Track.Path), "previous")
			stamp, _ := media.FileStamp(backupOf(v.Track.Path))
			if e := s.RecordSave(v.Track, media.Receipt{Path: v.Track.Path, Backup: backupOf(v.Track.Path), Before: stamp, After: v.Track.Stamp, BeforeRevision: "before", AfterRevision: "after"}); e != nil {
				t.Fatal(e)
			}
			move := mode == "move"
			if !move {
				if _, e := s.db.Exec("INSERT INTO echo_links VALUES(?,?,?,?,?)", v.Track.ID, "echo", "1", v.Track.Path, 1); e != nil {
					t.Fatal(e)
				}
				p, e := s.PlanArchive(ctx, dest, "", []ArchiveTarget{track}, true)
				if e != nil || p.Ready() || !strings.Contains(strings.Join(p.Rows[0].Issues, " "), "ECHO") {
					t.Fatal(p, e)
				}
			}
			const m3u = "#EXTM3U\na.wav\na.wav\nother.wav\nhttps://example.com/a.wav\n"
			const cue = "FILE a.wav WAVE\r\n TRACK 01 AUDIO\r\n INDEX 01 00:00:00\r\n"
			putRenameFile(t, filepath.Join(src, "list.m3u8"), m3u)
			putRenameFile(t, filepath.Join(src, "album.cue"), cue)
			p := testArchivePlan(t, s, dest, move, track)
			if _, e := os.Lstat(out); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("preview wrote files")
			}
			if e := s.ExecuteArchive(ctx, p, nil); e != nil {
				t.Fatal(e)
			}
			assertRenameFile(t, to, "audio a.wav")
			assertRenameFile(t, media.TagPath(to), "sidecar")
			assertRenameFile(t, filepath.Join(out, "new name.zh.lrc"), "lyric")
			for _, d := range []string{src, out} {
				assertRenameFile(t, filepath.Join(d, "folder.jpg"), "cover")
			}
			other, _ := playlist.RelativeEntry(out, filepath.Join(src, "other.wav"))
			assertRenameFile(t, filepath.Join(out, "list.m3u8"), "#EXTM3U\nnew name.wav\nnew name.wav\n"+other+"\nhttps://example.com/a.wav\n")
			assertRenameFile(t, filepath.Join(out, "album.cue"), strings.Replace(cue, "a.wav", "\"new name.wav\"", 1))
			after, e := s.Track(v.Track.ID)
			if e != nil {
				t.Fatal(e)
			}
			if move {
				if after.Path != to || after.FileKey == "" {
					t.Fatal(after)
				}
				for _, old := range []string{v.Track.Path, media.TagPath(v.Track.Path), backupOf(v.Track.Path), filepath.Join(src, "a.zh.lrc")} {
					if _, e = os.Stat(old); !errors.Is(e, os.ErrNotExist) {
						t.Fatal(old, e)
					}
				}
				files, e := os.ReadDir(p.BackupExample())
				if e != nil || len(files) != 6 {
					t.Fatal(files, e)
				}
				assertRenameFile(t, backupOf(to), "previous")
				r, ok := s.Receipt(to)
				if !ok || r.BeforeRevision != "before" || r.AfterRevision != "after" || r.Backup != backupOf(to) {
					t.Fatal(r)
				}
				if _, ok = s.Receipt(v.Track.Path); ok {
					t.Fatal("left old receipt")
				}
				rel, _ := playlist.RelativeEntry(src, to)
				assertRenameFile(t, filepath.Join(src, "list.m3u8"), strings.Replace(m3u, "a.wav", rel, 2))
				assertRenameFile(t, filepath.Join(src, "album.cue"), strings.Replace(cue, "a.wav", "\""+rel+"\"", 1))
				res, e := s.Query(ctx, Query{Text: "new name"})
				if e != nil || res.IDs.Len() != 1 {
					t.Fatal(e, res)
				}
			} else {
				if after.Path != v.Track.Path {
					t.Fatal(after)
				}
				assertRenameFile(t, v.Track.Path, "audio a.wav")
				assertRenameFile(t, filepath.Join(src, "list.m3u8"), m3u)
				assertRenameFile(t, filepath.Join(src, "album.cue"), cue)
				assertRenameFile(t, backupOf(v.Track.Path), "previous")
			}
			if yes, e := s.RecoverArchive(ctx); yes || e != nil {
				t.Fatal(yes, e)
			}
		})
	}
}
func TestArchiveConflicts(t *testing.T) {
	for _, mode := range []string{"late", "destination", "edit", "cancel", "lyrics", "same-stem", "replaced-root"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := newStore(t)
			src, dest := t.TempDir(), t.TempDir()
			a := renameTrack(t, s, src, "z.wav", "a.wav")
			to := filepath.Join(dest, "new", "a.wav")
			putRenameFile(t, filepath.Join(src, "z.lrc"), "old")
			v := ArchiveTarget{Track: a.Track, To: to}
			p := testArchivePlan(t, s, dest, true, v)
			switch mode {
			case "replaced-root":
				moved := filepath.Join(t.TempDir(), "original")
				if err := os.Rename(dest, moved); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(dest, 0700); err != nil {
					t.Fatal(err)
				}
			case "destination":
				putRenameFile(t, to, "untouched")
			case "edit":
				putRenameFile(t, filepath.Join(src, "z.lrc"), "changed")
			case "lyrics":
				putRenameFile(t, filepath.Join(filepath.Dir(to), "a.word.lrc"), "another")
			case "same-stem":
				putRenameFile(t, filepath.Join(filepath.Dir(to), "a.mp3"), "another")
			}
			err := s.ExecuteArchive(ctx, p, func(i, n int) {
				if i == 1 {
					if mode == "cancel" {
						cancel()
					}
					if mode == "late" {
						putRenameFile(t, to, "untouched")
					}
				}
			})
			if err == nil {
				t.Fatal("unexpected success", mode)
			}
			if mode == "late" || mode == "destination" {
				assertRenameFile(t, to, "untouched")
			}
			assertRenameFile(t, a.Track.Path, "audio z.wav")
			if ok, e := s.RecoverArchive(t.Context()); ok || e != nil {
				t.Fatal(ok, e)
			}
		})
	}
}

func TestArchiveRecovery(t *testing.T) {
	for _, mode := range []string{"staging", "committing", "occupied"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			db := filepath.Join(t.TempDir(), "test.sqlite")
			s, e := Open(db)
			if e != nil {
				t.Fatal(e)
			}
			src, dest := t.TempDir(), t.TempDir()
			a := renameTrack(t, s, src, "a.wav", "b.wav")
			to := filepath.Join(dest, "new", "b.wav")
			putRenameFile(t, filepath.Join(src, "list.m3u8"), "a.wav\n")
			p := testArchivePlan(t, s, dest, true, ArchiveTarget{Track: a.Track, To: to})
			e = s.archiveLease(ctx, func(c *sql.Conn) error {
				j := newArchiveJob(p)
				if e := j.reserve(ctx); e != nil {
					return e
				}
				if e := j.persist(ctx, c); e != nil {
					return e
				}
				for i := range p.files {
					if e := j.stage(ctx, i); e != nil {
						return e
					}
				}
				if mode == "staging" {
					return nil
				}
				j.order()
				if e := j.persist(ctx, c); e != nil {
					return e
				}
				for i := range j.Steps {
					if e := j.publish(ctx, &j.Steps[i]); e != nil {
						return e
					}
				}
				return j.verifyPublished(ctx) // simulate process loss before the index transaction
			})
			if e != nil {
				t.Fatal(e)
			}
			s.Close()
			s, e = Open(db)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if mode == "occupied" {
				putRenameFile(t, a.Track.Path, "new occupant")
				if _, e = s.RecoverArchive(ctx); e == nil {
					t.Fatal("overwrote unrelated file")
				}
				assertRenameFile(t, a.Track.Path, "new occupant")
				if e = os.Rename(a.Track.Path, a.Track.Path+".other"); e != nil {
					t.Fatal(e)
				}
			}
			if ok, e := s.RecoverArchive(ctx); !ok || e != nil {
				t.Fatal(ok, e)
			}
			assertRenameFile(t, a.Track.Path, "audio a.wav")
			assertRenameFile(t, filepath.Join(src, "list.m3u8"), "a.wav\n")
			if entries, e := os.ReadDir(filepath.Dir(to)); e != nil || len(entries) > 0 {
				t.Fatal(entries, e)
			}
			if ok, e := s.RecoverArchive(ctx); ok || e != nil {
				t.Fatal(ok, e)
			}
		})
	}
}
