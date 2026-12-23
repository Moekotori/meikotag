package library

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"meikotag/internal/media"
)

func TestRenameAUWithCueAndRestore(t *testing.T) {
	ctx, dir, s := t.Context(), t.TempDir(), newStore(t)
	src, dst := filepath.Join(dir, "風.au"), filepath.Join(dir, "新 曲.au")
	audio := []byte(".snd")
	for _, n := range []uint32{24, 16, 3, 8000, 1} {
		audio = binary.BigEndian.AppendUint32(audio, n)
	}
	audio = append(audio, "1234567890abcdef"...)
	putRenameFile(t, src, string(audio))
	list := filepath.Join(dir, "专辑.cue")
	encode := func(s string) string {
		data := []byte{0xff, 0xfe}
		for _, u := range utf16.Encode([]rune(s)) {
			data = binary.LittleEndian.AppendUint16(data, u)
		}
		return string(data)
	}
	before := "TITLE \"風.au\"\r\nFILE 風.au WAVE\r\n  TRACK 01 AUDIO\r\n    INDEX 01 00:00:00\r\n"
	putRenameFile(t, list, encode(before))
	r, err := media.Read(src)
	if err != nil {
		t.Fatal(err)
	}
	tracks := []media.Summary{r.Summary}
	if err = s.Put(tracks); err != nil {
		t.Fatal(err)
	}
	r.ID = tracks[0].ID
	r, rec, err := media.Save(ctx, r, media.Patch{Tags: media.Tags{"TITLE": {"雨 🌧"}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordSave(r.Summary, rec); err != nil {
		t.Fatal(err)
	}
	occupied := filepath.Join(dir, "claimed.au")
	putRenameFile(t, media.TagPath(occupied), "unrelated")
	blocked, err := s.PlanRenames(ctx, []RenameRequest{{Track: r.Summary, To: occupied}}, "")
	if err != nil || len(blocked) != 1 || blocked[0].Err == nil {
		t.Fatal("destination has a companion", blocked, err)
	}
	assertRenameFile(t, media.TagPath(occupied), "unrelated")
	plans, err := s.PlanRenames(ctx, []RenameRequest{{Track: r.Summary, To: dst}}, "")
	if err != nil || len(plans) != 1 || plans[0].Err != nil || len(plans[0].Playlists) != 1 {
		t.Fatal(plans, err)
	}
	assertRenameFile(t, list, encode(before))
	if err = s.RenameBatch(ctx, plans); err != nil {
		t.Fatal(err)
	}
	assertRenameFile(t, list, encode(strings.Replace(before, "FILE 風.au", "FILE \"新 曲.au\"", 1)))
	got, err := media.Read(dst)
	if err != nil || got.Title != "雨 🌧" {
		t.Fatal(got.Title, err)
	}
	receipt, ok := s.Receipt(dst)
	if !ok || receipt.Backup != backupOf(dst) || got.ExternalTags() {
		t.Fatal(receipt)
	}
	restored, err := media.Restore(receipt)
	if err != nil || restored.Revision != rec.BeforeRevision {
		t.Fatal(restored.Tags, err)
	}
	assertRenameFile(t, dst, string(audio))
}
