package uiapp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/echo"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func TestQuickLyricsKeepAllValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.flac")
	buf := append([]byte("fLaC\x80\x00\x00\x22"), make([]byte, 34+512)...)
	binary.BigEndian.PutUint64(buf[18:], uint64(44100)<<44|1<<41|15<<36|44100)
	if e := os.WriteFile(path, buf, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := media.Read(path)
	if e != nil {
		t.Fatal(e)
	}
	_, _, e = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"LYRICS": {"main-A", "second-B", "third-C"}}}, false)
	if e != nil {
		t.Fatal(e)
	}
	a, tt := newTestView(t, path)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	tt.Advance(time.Second)
	if e := tt.Click("歌词"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if e := tt.Focus("内嵌歌词"); e != nil {
		t.Fatal(e)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new-A")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyS)
	eventually(t, tt, func() bool { return !a.writing.Peek() && a.dirty.PeekLen() == 0 })
	got, e := media.Read(path)
	if e != nil || !slices.Equal(got.Tags["LYRICS"], []string{"new-A", "second-B", "third-C"}) {
		t.Fatal(e, got.Tags)
	}
	patch := (echo.TableRow{Tags: media.Tags{"LYRICS": {"table-A"}}}).Patch(got)
	if !slices.Equal(patch.Tags["LYRICS"], []string{"table-A", "second-B", "third-C"}) {
		t.Fatal(patch)
	}
}
func TestReviewTableBeforeEditing(t *testing.T) {
	file := tempWave(t)
	path := filepath.Join(t.TempDir(), "review.tsv")
	if e := os.WriteFile(path, []byte("filename\ttitle\n"+filepath.Base(file)+"\tReview\n"), 0600); e != nil {
		t.Fatal(e)
	}
	original, _ := os.ReadFile(file)
	a, tt := newTestView(t, file)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	for _, cancel := range []bool{true, false} {
		a.c.Post(func() { a.tableFiles([]string{path}, false, false) })
		eventually(t, tt, func() bool { return a.tableReview.Peek() != nil && tt.HasText("Review") })
		tt.Advance(time.Second)
		if a.dirty.PeekLen() != 0 {
			t.Fatal("changed before approval")
		}
		action := "载入草稿"
		if cancel {
			action = "取消"
		}
		if e := tt.Click(action); e != nil {
			t.Fatal(e)
		}
		eventually(t, tt, func() bool { return a.tableReview.Peek() == nil && !a.writing.Peek() })
		tt.Advance(time.Second)
		if cancel && a.dirty.PeekLen() != 0 {
			t.Fatal("imported after cancel")
		}
	}
	eventually(t, tt, func() bool { return a.current.Peek() != nil && a.current.Peek().track().Title == "Review" })
	if got, _ := os.ReadFile(file); !bytes.Equal(got, original) || a.dirty.PeekLen() != 1 {
		t.Fatal("preview modified audio")
	}
}

func TestExportAndLoadMultipleTables(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db, e := library.Open(filepath.Join(dir, "test.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	file := tempWave(t)
	var items []media.Summary
	var ids []int64
	for i := 1; i <= echo.MaxRows+1; i++ {
		name := filepath.Join(dir, fmt.Sprintf("sound-%03d.wav", i))
		if err := os.Link(file, name); err != nil {
			t.Fatal(err)
		}
		items = append(items, media.Summary{Path: name, Title: "T", Format: "WAV"})
		ids = append(ids, int64(i))
	}
	if e = db.Put(items); e != nil {
		t.Fatal(e)
	}
	export := func(emit func([]byte) error) error { return db.ExportSheets(ctx, slices.Values(ids), true, emit) }
	path, n, e := writeParts(ctx, filepath.Join(dir, "songs.tsv"), ".tsv", export)
	if e != nil || n != 2 {
		t.Fatal(e, n)
	}
	paths := []string{filepath.Join(path, "0001.tsv"), filepath.Join(path, "0002.tsv")}
	for i, v := range paths {
		rows, err := echo.ReadTable(v)
		if err != nil || len(rows) != []int{200, 1}[i] {
			t.Fatal(err, len(rows))
		}
		rows[0].Tags["TITLE"] = []string{fmt.Sprint(i)}
		b, err := echo.EncodeTable(rows, true)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(v, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.PreviewTables(ctx, slices.Values(ids), append(paths, paths[1])); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatal(err)
	}
	p, err := db.PreviewTables(ctx, slices.Values(ids), paths)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Tracks != 2 || p.Rows != 201 || p.Fields != 2 {
		t.Fatal(p)
	}
	d, e := p.Diff(ctx, 2)
	if e != nil || d.After.First("TITLE") != "1" {
		t.Fatal(d, e)
	}
	changed, e := db.ImportPreview(ctx, p)
	if e != nil || !slices.Equal(changed, []int64{1, 201}) {
		t.Fatal(e, changed)
	}
	if _, e = db.ImportPreview(ctx, p); e == nil {
		t.Fatal("overwrote drafts")
	}
	if e = export(func(raw []byte) error {
		rows, err := echo.DecodeTable(raw)
		if err == nil && len(rows[0].Tags["TITLE"]) == 0 {
			t.Fatal("missing lazy draft")
		}
		return err
	}); e != nil {
		t.Fatal(e)
	}
}
func TestTableSplitBytesAndFailedExport(t *testing.T) {
	pages := 0
	w := echo.TableWriter{Lyrics: true, Emit: func(data []byte) error {
		pages++
		if len(data) > echo.TableLimit {
			t.Fatal(len(data))
		}
		rows, err := echo.DecodeTable(data)
		if len(rows) != 1 {
			t.Fatal(len(rows))
		}
		return err
	}}
	for _, n := range []string{"a", "b"} {
		if e := w.Append(echo.TableRow{Filename: n, Tags: media.Tags{"LYRICS": {strings.Repeat("词\n\"", 100000)}}}); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Flush(); e != nil || pages != 2 {
		t.Fatal(e, pages)
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "items.tsv")
	if e := os.WriteFile(f, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	_, _, e := writeParts(t.Context(), f, ".tsv", func(emit func([]byte) error) error {
		if err := emit([]byte("test")); err != nil {
			return err
		}
		return errors.New("cancel")
	})
	got, _ := os.ReadFile(f)
	entries, _ := os.ReadDir(dir)
	if e == nil || string(got) != "original" || len(entries) != 1 {
		t.Fatal(e, string(got), entries)
	}
}
