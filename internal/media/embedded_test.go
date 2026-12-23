package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// Called by the format-specific fixtures. Read a renamed copy of the
// edited file in isolation, without either its backup or a companion.
func checkEmbeddedFixture(t *testing.T, r Record, before []byte) {
	t.Helper()
	if r.EmbeddedFields() == "" {
		return
	}
	key := "TITLE"
	switch r.Format {
	case "SOX", "VOC", "SF", "IRCAM", "SNDF", "HCA", "DTSHD", "DTSMA", "DTSHR":
		key = "COMMENT"
	case "AY", "DSS", "DS2":
		key = "ARTIST"
	}
	p := Patch{Tags: Tags{key: {"雨"}}}
	if r.SoundProgram() {
		p.Tags["ALBUM"] = []string{"Game"}
		p.Tags["ARTIST"] = []string{"音乐家"}
	}
	if r.EmbeddedFields() == "APEv2" || r.EmbeddedFields() == "RIFF+ID3" || r.EmbeddedFields() == "ID3" {
		p.Tags["LYRICS"] = []string{"[00:00]歌\n[00:02]Moon"}
		p.Cover, p.ChangeCover = cover(t), true
	}
	next, rec, e := Save(t.Context(), r, p, true)
	if e != nil || next.ExternalTags() || rec.Backup != backupPath(r.Path) {
		t.Fatalf("%s expected embedded %s, %v %s", r.Format, key, e, rec.Backup)
	}
	if _, e = os.Lstat(TagPath(r.Path)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("unexpected companion", e)
	}
	raw, e := os.ReadFile(r.Path)
	if e != nil || bytes.Equal(raw, before) {
		t.Fatal("no embedded change", e)
	}
	if r.SoundProgram() {
		n := 16 + int(le.Uint32(before[4:])) + int(le.Uint32(before[8:]))
		if !bytes.Equal(raw[:n], before[:n]) || !bytes.Contains(raw, []byte("_lib=../missing.psflib\n")) {
			t.Fatal("changed PSF data or library")
		}
	}
	copyPath := fixture(t, extension(r.Path), raw)
	again, e := Read(copyPath)
	if e != nil || again.Tags.First(key) != "雨" || again.Revision != next.Revision || !bytes.Equal(p.Cover, again.Cover) {
		t.Fatal("isolated read", e, again.Summary)
	}
	s, e := Probe(copyPath)
	if e != nil || s.Title != again.Title || s.HasCover != again.HasCover || s.HasLyrics != again.HasLyrics {
		t.Fatalf("probe %s: %v %+v / %+v", r.Format, e, s, again.Summary)
	}
	if _, _, e = Save(t.Context(), r, p, true); !errors.Is(e, ErrChanged) {
		t.Fatal("missed changed audio", e)
	}
	back, e := Restore(rec)
	if e != nil || back.Revision != r.Revision {
		t.Fatal("restore", r.Format, e)
	}
	raw, e = os.ReadFile(r.Path)
	if e != nil || !bytes.Equal(raw, before) {
		t.Fatal("restored audio mismatch", e)
	}
}

func TestEmbeddedFallback(t *testing.T) {
	before := sampleGameMusic(t)["mod"]
	path := fixture(t, "mod", before)
	r, e := Read(path)
	if e != nil {
		t.Fatal(e)
	}
	next, rec, e := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {strings.Repeat("星", 21)}}}, true)
	if e != nil || !next.HasCompanion() || rec.Backup != backupPath(TagPath(path)) {
		t.Fatal("long title", e)
	}
	second, _, e := Save(t.Context(), next, Patch{Tags: Tags{"TITLE": {"Fits"}}}, true)
	if e != nil || !second.HasCompanion() {
		t.Fatal("existing label", e)
	}
	if raw, e := os.ReadFile(path); e != nil || !bytes.Equal(raw, before) {
		t.Fatal("overwrote audio", e)
	}
}

func TestEmbeddedMessages(t *testing.T) {
	for _, kind := range []string{"it", "spc"} {
		data := sampleGameMusic(t)[kind]
		p := Patch{Tags: Tags{"TITLE": {"雨"}, "COMMENT": {"Music"}}}
		if kind == "spc" {
			clear(data[46:211])
			data[35] = 0x1b
			p.Tags["ARTIST"] = []string{"123ABC"}
		} else {
			p.Tags["COMMENT"] = []string{"Intro\nVerse"}
		}
		path := fixture(t, kind, data)
		r, e := Read(path)
		if e != nil {
			t.Fatal(e)
		}
		after, rec, e := Save(t.Context(), r, p, true)
		if e != nil || after.ExternalTags() || after.Tags.First("COMMENT") != p.Tags.First("COMMENT") {
			t.Fatal(kind, after.Summary, e)
		}
		if _, e := Restore(rec); e != nil {
			t.Fatal(e)
		}
	}
}

func TestEmbeddedKSS(t *testing.T) {
	b := make([]byte, 32+64+26+12)
	copy(b, "KSSX")
	b[6], b[14], b[16] = 64, 16, 64
	copy(b[96:], "INFO")
	b[104] = 1
	copy(b[122:], "A song")
	checkCompanionRoundTrip(t, fixture(t, "kss", b))
}

func TestEmbeddedConflict(t *testing.T) {
	before := sampleGameMusic(t)["mod"]
	path := fixture(t, "mod", before)
	r, e := Read(path)
	if e != nil {
		t.Fatal(e)
	}
	// A newly arrived companion with identical fields has the same
	// metadata revision. It still changes the destination of a save.
	addLabel := func(r Record) error {
		doc, e := json.Marshal(sideDocument{Source: r.discID, Tags: r.Tags})
		if e != nil {
			return e
		}
		return os.WriteFile(TagPath(path), append(le.AppendUint32([]byte(sideMagic), uint32(len(doc))), doc...), 0600)
	}
	p := Patch{Tags: Tags{"TITLE": {"New"}}}
	if _, _, e = SaveGuarded(t.Context(), r, p, true, func() error { return addLabel(r) }); !errors.Is(e, ErrChanged) {
		t.Fatal("unexpected save", e)
	}
	if raw, e := os.ReadFile(path); e != nil || !bytes.Equal(raw, before) {
		t.Fatal("modified input", e)
	}
	if e = os.Remove(TagPath(path)); e != nil {
		t.Fatal(e)
	}
	next, receipt, e := Save(t.Context(), r, p, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = addLabel(next); e != nil {
		t.Fatal(e)
	}
	if _, e = Restore(receipt); !errors.Is(e, ErrChanged) {
		t.Fatal("unexpected audio restore", e)
	}
	label, e := Read(path)
	if e != nil || !label.HasCompanion() || label.Revision != next.Revision {
		t.Fatal(e)
	}
	_, receipt, e = Save(t.Context(), label, p, true)
	if e != nil || !receipt.SidecarBackup() {
		t.Fatal("label save", e)
	}
	if e = os.Remove(TagPath(path)); e != nil {
		t.Fatal(e)
	}
	if _, e = Restore(receipt); !errors.Is(e, ErrChanged) {
		t.Fatal("unexpected companion restore", e)
	}
}

func TestEmbeddedDTSInfoSlot(t *testing.T) {
	input := portableFixture(t, "dtshd")
	data := append([]byte{}, input[:32]...)
	data = append(data, be.AppendUint64([]byte("FILEINFO"), 12)...)
	data = append(data, []byte("short\x00\x00\x00\x00\x00\x00\x00")...)
	data = append(data, input[32:]...)
	r, e := Read(fixture(t, "dtshd", data))
	if e != nil || r.Tags.First("COMMENT") != "short" {
		t.Fatal(e, r.Tags)
	}
	next, _, e := Save(t.Context(), r, Patch{Tags: Tags{"COMMENT": {"updated"}}}, true)
	if e != nil || next.Size != r.Size || next.ExternalTags() || next.Tags.First("COMMENT") != "updated" {
		t.Fatal(e, next.Tags)
	}
	raw, e := os.ReadFile(r.Path)
	if e != nil || !bytes.Equal(raw[60:], data[60:]) {
		t.Fatal("moved stream", e)
	}
	next, _, e = Save(t.Context(), next, Patch{Tags: Tags{"COMMENT": {"exceeds the slot"}}}, true)
	if e != nil || !next.HasCompanion() {
		t.Fatal("overflow", e)
	}
}
