package library

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

func putRenameFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func assertRenameFile(t *testing.T, path, text string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != text {
		t.Fatalf("%s: %q want %q (%v)", path, got, text, err)
	}
}
func renameTrack(t *testing.T, s *Store, dir, from, to string) RenameRequest {
	t.Helper()
	path := filepath.Join(dir, from)
	putRenameFile(t, path, "audio "+from)
	stamp, err := media.FileStamp(path)
	if err != nil {
		t.Fatal(err)
	}
	tracks := []media.Summary{{Path: path, Stamp: stamp, Format: "WAV"}}
	if err = s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	return RenameRequest{Track: tracks[0], To: filepath.Join(dir, to)}
}
func TestLinkedRenameSelection(t *testing.T) {
	for _, selection := range []string{"both", "first"} {
		t.Run(selection, func(t *testing.T) {
			ctx := t.Context()
			s := newStore(t)
			root := t.TempDir()
			dir := filepath.Join(root, "CD1")
			a := renameTrack(t, s, dir, "a.wav", "甲.wav")
			b := renameTrack(t, s, dir, "b.wav", "乙.wav")
			suffixes := []string{".lrc", ".tlrc", ".rlrc", ".zh-Hans.lrc", ".WAV.word.ttml", ".echo-lyrics.json", ".lyricsfile.yml", ".trans.lrc.gz", ".WAV.srt.bz2", ".Word.YRC.ZIP"}
			for _, suffix := range suffixes {
				putRenameFile(t, filepath.Join(dir, "a"+suffix), "lyrics "+suffix)
			}
			for _, suffix := range []string{".json", ".config.yaml", ".cover.lrc", ".bak", ".zip", ".json.gz", ".mid.zip", ".config.yml.bz2", ".lrc.gz.zip"} {
				putRenameFile(t, filepath.Join(dir, "a"+suffix), "keep")
			}
			putRenameFile(t, filepath.Join(dir, "b.lrc"), "second")
			list := filepath.Join(root, "album.m3u8")
			original := "\ufeff#EXTM3U\r\nCD1/a.wav\r\nCD1/b.wav\r\nCD1/a.wav\r\nCD1/a.tlrc\r\nCD2/a.wav\r\n"
			putRenameFile(t, list, original)
			central := filepath.Join(root, "Lists", "Chinese", "2026.pls")
			putRenameFile(t, central, "[playlist]\nFile1=../../CD1/a.wav\nFile2=../../CD1/b.wav\n")
			common := filepath.Join(root, "Playlists", "test.m3u")
			putRenameFile(t, common, "../CD1/a.wav\n")
			plans, err := s.PlanRenames(ctx, []RenameRequest{a, b}, filepath.Join(root, "Lists"))
			if err != nil {
				t.Fatal(err)
			}
			if plans[0].Err != nil || plans[1].Err != nil || len(plans[0].Lyrics) != len(suffixes) || len(plans[0].Playlists) != 3 || len(plans[1].Playlists) != 2 {
				t.Fatal(plans)
			}
			assertRenameFile(t, list, original)
			if _, err = os.Stat(filepath.Join(root, media.BackupFolder)); !os.IsNotExist(err) {
				t.Fatal("preview created backup folder")
			}
			second := "乙"
			if selection == "first" {
				plans = plans[:1]
				second = "b"
			}
			if err := s.RenameBatch(ctx, plans); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range suffixes {
				assertRenameFile(t, filepath.Join(dir, "甲"+suffix), "lyrics "+suffix)
				if _, err := os.Stat(filepath.Join(dir, "a"+suffix)); !os.IsNotExist(err) {
					t.Fatal("original lyric still present")
				}
			}
			for _, suffix := range []string{".json", ".config.yaml", ".cover.lrc", ".bak", ".zip", ".json.gz", ".mid.zip", ".config.yml.bz2", ".lrc.gz.zip"} {
				assertRenameFile(t, filepath.Join(dir, "a"+suffix), "keep")
			}
			assertRenameFile(t, filepath.Join(dir, second+".lrc"), "second")
			assertRenameFile(t, filepath.Join(dir, second+".wav"), "audio b.wav")
			assertRenameFile(t, list, "\ufeff#EXTM3U\r\nCD1/甲.wav\r\nCD1/"+second+".wav\r\nCD1/甲.wav\r\nCD1/甲.tlrc\r\nCD2/a.wav\r\n")
			assertRenameFile(t, central, "[playlist]\nFile1=../../CD1/甲.wav\nFile2=../../CD1/"+second+".wav\n")
			assertRenameFile(t, common, "../CD1/甲.wav\n")
			copies, err := os.ReadDir(filepath.Join(root, media.BackupFolder))
			if err != nil || len(copies) != 1 {
				t.Fatal(err, copies)
			}
			assertRenameFile(t, filepath.Join(root, media.BackupFolder, copies[0].Name()), original)
		})
	}
}

func TestLinkedRenameConflict(t *testing.T) {
	for _, kind := range []string{"lyrics target", "shared lyrics", "ambiguous language", "stale lyrics", "replaced lyric", "replaced audio", "stale playlist", "new matching playlist", "cancel", "changed companion owner"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			s := newStore(t)
			dir := filepath.Join(t.TempDir(), "album")
			a := renameTrack(t, s, dir, "old.wav", "new.wav")
			original := filepath.Join(dir, "old.lrc")
			list := filepath.Join(dir, "tracks.m3u8")
			putRenameFile(t, original, "original")
			putRenameFile(t, list, "old.wav\n#1")
			switch kind {
			case "lyrics target":
				putRenameFile(t, filepath.Join(dir, "new.lrc"), "unrelated")
			case "shared lyrics":
				putRenameFile(t, filepath.Join(dir, "old.mp3"), "other")
			case "ambiguous language":
				putRenameFile(t, filepath.Join(dir, "old.en.mp3"), "other")
				putRenameFile(t, filepath.Join(dir, "old.en.lrc"), "ambiguous")
			}
			p, err := s.PlanRename(ctx, a.Track, a.To)
			if kind == "lyrics target" || kind == "shared lyrics" || kind == "ambiguous language" {
				if err == nil {
					t.Fatalf("accepted %s", kind)
				}
				if kind == "lyrics target" {
					assertRenameFile(t, filepath.Join(dir, "new.lrc"), "unrelated")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "stale lyrics":
				putRenameFile(t, original, "new contents")
			case "replaced lyric", "replaced audio":
				file := original
				if kind == "replaced audio" {
					file = a.Track.Path
				}
				fi, e := os.Stat(file)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Rename(file, file+".old"); e != nil {
					t.Fatal(e)
				}
				putRenameFile(t, file, strings.Repeat("x", int(fi.Size())))
				if e = os.Chtimes(file, fi.ModTime(), fi.ModTime()); e != nil {
					t.Fatal(e)
				}
			case "changed companion owner":
				putRenameFile(t, filepath.Join(dir, "new.mp3"), "other")
			case "stale playlist":
				old, err := os.Stat(list)
				if err != nil {
					t.Fatal(err)
				}
				putRenameFile(t, list, "old.wav\n#2")
				if err = os.Chtimes(list, old.ModTime(), old.ModTime()); err != nil {
					t.Fatal(err)
				}
			case "new matching playlist":
				putRenameFile(t, filepath.Join(dir, "added.m3u"), "old.wav")
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if err = s.Rename(ctx, p); err == nil {
				t.Fatal("stale plan succeeded")
			}
			if kind == "replaced audio" {
				assertRenameFile(t, a.Track.Path, strings.Repeat("x", len("audio old.wav")))
			} else {
				assertRenameFile(t, a.Track.Path, "audio old.wav")
			}
			if kind == "stale playlist" {
				assertRenameFile(t, list, "old.wav\n#2")
			}
			if kind == "stale lyrics" {
				assertRenameFile(t, original, "new contents")
			}
			if _, e := os.Stat(a.To); !errors.Is(e, os.ErrNotExist) {
				t.Fatal(e)
			}
			assertNoPlaylistTemps(t, dir)
		})
	}
}

func assertNoPlaylistTemps(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name(), ".meikotag-list-") {
			t.Fatal("leaked staging file", file.Name())
		}
	}
}

func TestLinkedRenameRollback(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	root := t.TempDir()
	dir := filepath.Join(root, "audio")
	a := renameTrack(t, s, dir, "a.wav", "renamed.wav")
	b := renameTrack(t, s, dir, "b.wav", "last.wav")
	lyric := filepath.Join(dir, "a.lrc")
	putRenameFile(t, lyric, "main")
	zipped := filepath.Join(dir, "a.wav.zh.lrc.zip")
	putRenameFile(t, zipped, "opaque bytes")
	first := filepath.Join(dir, "first.m3u")
	last := filepath.Join(root, "z", "last.m3u8")
	putRenameFile(t, first, "a.wav\nb.wav")
	putRenameFile(t, last, "../audio/b.wav")
	plans, err := s.PlanRenames(ctx, []RenameRequest{a, b}, filepath.Dir(last))
	if err != nil {
		t.Fatal(err)
	}
	// Fail at the last playlist, after both audios, the lyric and first
	// playlist have been moved. The original backup path must not be touched.
	blocked := filepath.Join(filepath.Dir(last), media.BackupFolder)
	putRenameFile(t, blocked, "reserved")
	if err = s.RenameBatch(ctx, plans); err == nil || !strings.Contains(err.Error(), "备份目录") {
		t.Fatal(err)
	}
	for _, r := range []RenameRequest{a, b} {
		assertRenameFile(t, r.Track.Path, "audio "+filepath.Base(r.Track.Path))
		if _, e := os.Stat(r.To); !errors.Is(e, os.ErrNotExist) {
			t.Fatal(e)
		}
		if found, e := s.Track(r.Track.ID); e != nil || found.Path != r.Track.Path {
			t.Fatal(found, e)
		}
	}
	assertRenameFile(t, lyric, "main")
	assertRenameFile(t, zipped, "opaque bytes")
	if _, err := os.Lstat(filepath.Join(dir, "renamed.wav.zh.lrc.zip")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("compressed lyric left behind", err)
	}
	assertRenameFile(t, first, "a.wav\nb.wav")
	assertRenameFile(t, last, "../audio/b.wav")
	assertRenameFile(t, blocked, "reserved")
	assertNoPlaylistTemps(t, dir)
	assertNoPlaylistTemps(t, filepath.Dir(last))
}

func TestRenameCompressedConflict(t *testing.T) {
	for _, kind := range []string{"occupied", "shared", "stale"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			dir := t.TempDir()
			a := renameTrack(t, s, dir, "a.wav", "new.wav")
			src := filepath.Join(dir, "a.fr.srt.gz")
			dst := filepath.Join(dir, "new.fr.srt.gz")
			putRenameFile(t, src, "saved")
			if kind == "occupied" {
				putRenameFile(t, dst, "existing")
			}
			if kind == "shared" {
				putRenameFile(t, filepath.Join(dir, "a.fr.mp3"), "sibling")
			}
			plan, err := s.PlanRename(t.Context(), a.Track, a.To)
			if kind == "stale" {
				if err != nil || len(plan.Lyrics) != 1 {
					t.Fatal("missing lyric in plan", err)
				}
				putRenameFile(t, src, "new contents")
				if s.Rename(t.Context(), plan) == nil {
					t.Fatal("accepted a modified companion")
				}
				assertRenameFile(t, src, "new contents")
			} else {
				if err == nil {
					t.Fatal("accepted conflicting companion")
				}
				assertRenameFile(t, src, "saved")
				if kind == "occupied" {
					assertRenameFile(t, dst, "existing")
				}
			}
			assertRenameFile(t, a.Track.Path, "audio a.wav")
		})
	}
}

func TestLinkedCompressedContent(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t)
	song := renameTrack(t, s, dir, "song.wav", "new.wav")
	const line = "[00:02.00]归途"
	var buf bytes.Buffer
	g := gzip.NewWriter(&buf)
	if _, err := g.Write([]byte(line)); err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	putRenameFile(t, filepath.Join(dir, "song.WAV.Trans.LRC.GZ"), buf.String())
	p, err := s.PlanRename(t.Context(), song.Track, song.To)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Rename(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "new.WAV.Trans.LRC.GZ")
	names := lyrics.FindSidecars(t.Context(), song.To)
	if len(names) != 1 || names[0] != want || lyrics.Companion(want) != lyrics.Trans {
		t.Fatal(names)
	}
	assertRenameFile(t, want, buf.String())
	doc, err := lyrics.Open(want, "")
	if err != nil || doc.Text != line {
		t.Fatal(doc, err)
	}
}

func TestLanguageLikeAudioSuffix(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "song.it"), filepath.Join(dir, "new.it")
	putRenameFile(t, src, "track")
	putRenameFile(t, src+".lrc", "lyric")
	for _, shared := range []bool{false, true} {
		if shared {
			putRenameFile(t, filepath.Join(dir, "song.wav"), "second")
		}
		plans := []RenamePlan{{From: src, To: dst}}
		if err := findLyrics(t.Context(), dir, plans, []int{0}, listPaths{}); err != nil {
			t.Fatal(err)
		}
		p := plans[0]
		if shared && p.Err == nil {
			t.Fatal("accepted two owners")
		}
		if !shared && (p.Err != nil || len(p.Lyrics) != 1 || p.Lyrics[0].To != dst+".lrc") {
			t.Fatal(p.Err, p.Lyrics)
		}
	}
}
