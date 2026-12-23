package media

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleGameMusic(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	makeHeader := func(ext string, size int, prefix string) []byte {
		b := make([]byte, size)
		copy(b, prefix)
		files[ext] = b
		return b
	}
	title := []byte("Wind")
	b := makeHeader("mod", 1084+1024, "Wind")
	b[950] = 1
	copy(b[1080:], "M.K.")
	b = makeHeader("xm", 336+9, "Extended Module: Wind")
	b[37] = 26
	le.PutUint16(b[58:], 0x104)
	le.PutUint32(b[60:], 276)
	b[64], b[68], b[70], b[76], b[78], b[336], b[341] = 1, 4, 1, 6, 125, 9, 64
	b = makeHeader("it", 198, "IMPMWind")
	b[32], b[38], b[51] = 2, 1, 125
	b = makeHeader("s3m", 100, "Wind")
	b[28], b[29], b[32], b[36], b[50] = 26, 16, 2, 1, 125
	copy(b[44:], "SCRM")
	b = makeHeader("mtm", 66+128+192+64, "MTM\x10Wind")
	b[24], b[32], b[33] = 1, 64, 4
	b = makeHeader("nsf", 256, "NESM\x1a\x01\x03\x01")
	copy(b[14:], title)
	copy(b[46:], "Player")
	b = makeHeader("gbs", 256, "GBS\x01\x02\x01")
	copy(b[16:], title)
	b = makeHeader("sid", 180, "PSID\x00\x02\x00\x7c")
	b[15], b[17] = 1, 1
	copy(b[22:], title)
	b = makeHeader("spc", 0x10200, "SNES-SPC700 Sound File Data v0.30\x1a\x1a\x1a")
	copy(b[46:], title)
	copy(b[169:], "01003000Player")
	b = []byte("NSFE")
	for _, chunk := range [][2]string{{"INFO", "\x00\x80\x00\x80\x01\x80\x00\x00\x02\x00"}, {"DATA", "program"}, {"auth", "Wind\x00Player\x00"}, {"NEND", ""}} {
		b = le.AppendUint32(b, uint32(len(chunk[1])))
		b = append(b, chunk[0]...)
		b = append(b, chunk[1]...)
	}
	files["nsfe"] = b
	var fields []byte
	for _, s := range []string{"Wind", "風", "Game", "", "Console", "", "Player", "", "1996", "Author", "Notes"} {
		fields = append(fields, oldBytes(t, "UTF-16 LE", s)...)
		fields = append(fields, 0, 0)
	}
	b = make([]byte, 65)
	copy(b, "Vgm ")
	le.PutUint32(b[8:], 0x150)
	le.PutUint32(b[20:], 65-20)
	le.PutUint32(b[24:], 44100)
	b[64] = 0x66
	b = append(b, "Gd3 \x00\x01\x00\x00"...)
	b = le.AppendUint32(b, uint32(len(fields)))
	b = append(b, fields...)
	le.PutUint32(b[4:], uint32(len(b)-4))
	files["vgm"] = b
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	files["vgz"] = out.Bytes()
	return files
}

func TestGameMusicTags(t *testing.T) {
	for ext, data := range sampleGameMusic(t) {
		t.Run(ext, func(t *testing.T) {
			path := fixture(t, strings.ToUpper(ext), data)
			s, e := Probe(path)
			if e != nil || !Supported(path) || !MayHaveCompanion(path) || s.Title != "Wind" {
				t.Fatal(e, s)
			}
			r, e := Read(path)
			if e != nil || r.ExternalTags() || r.Title != s.Title || r.CanManagePictures() {
				t.Fatal(e, r.Summary)
			}
			switch ext {
			case "vgm", "vgz":
				if r.Tags.First("TITLE:ORIGINAL") != "風" || r.Album != "Game" || r.Artist != "Player" || r.Millis != 1000 {
					t.Fatal(r.Tags, r.Summary)
				}
			case "spc":
				if r.Millis != 13000 || r.Artist != "Player" {
					t.Fatal(r.Summary)
				}
			case "s3m", "xm", "it":
				if r.Tags.First("BPM") != "125" {
					t.Fatal(r.Tags)
				}
			case "nsfe", "gbs":
				if r.Tags.First("TRACKTOTAL") != "2" {
					t.Fatal(r.Tags)
				}
			}
			checkEmbeddedFixture(t, r, data)
			art := cover(t)
			p := Patch{Tags: Tags{"TITLE": {"風"}, "LYRICS": {"[00:01]歌"}}, ChangeCover: true, Cover: art}
			next, rec, e := Save(t.Context(), r, p, true)
			if e != nil || next.Title != "風" || !next.HasCover || !next.ExternalTags() {
				t.Fatal(e, next.Summary)
			}
			if _, _, e = Save(t.Context(), r, p, true); !errors.Is(e, ErrChanged) {
				t.Fatal("missed stale sidecar", e)
			}
			s, e = Probe(path)
			if e != nil || !s.HasLyrics || !s.HasCover || s.Title != next.Title {
				t.Fatal(e, s)
			}
			if pic, e := ReadCover(path); e != nil || !bytes.Equal(pic, art) {
				t.Fatal("picture", e)
			}
			if back, e := Restore(rec); e != nil || back.Title != r.Title || back.Revision != r.Revision {
				t.Fatal(e, back.Tags)
			}
			if now, e := os.ReadFile(path); e != nil || !bytes.Equal(now, data) {
				t.Fatal("source changed", e)
			}
		})
	}
}

func TestExtraRejectBadHeaders(t *testing.T) {
	for ext := range extraReaders {
		path := fixture(t, ext, make([]byte, 4096))
		if _, e := Read(path); e == nil {
			t.Errorf("accepted arbitrary .%s", ext)
		}
		if _, e := os.Lstat(TagPath(path)); !errors.Is(e, os.ErrNotExist) {
			t.Fatal(e)
		}
	}
	valid := sampleGameMusic(t)
	for _, ext := range []string{"mod", "xm", "s3m", "spc", "nsfe", "vgz", "vgm"} {
		raw := valid[ext]
		path := fixture(t, ext, raw[:len(raw)/2])
		if _, e := Probe(path); e == nil {
			t.Errorf("accepted truncated .%s", ext)
		}
	}
}

func TestIndependentTagClaims(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "first.au")
	side := TagPath(src)
	if err := checkBackupFolder(filepath.Dir(backupPath(side))); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{src, side, backupPath(side), backupPath(src)} {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := FileStamp(backupPath(src))
	if err != nil {
		t.Fatal(err)
	}
	after, err := FileStamp(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, e := Restore(Receipt{Path: src, Backup: backupPath(src), Before: before, After: after}); e == nil {
		t.Fatal("accepted a restore onto the audio source")
	}
	if data, e := os.ReadFile(src); e != nil || string(data) != "first.au" {
		t.Fatal(e, string(data))
	}
	var gate writeGate
	w, e := gate.acquireFor(t.Context(), src, true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer gate.release(w)
	for _, path := range []string{side, backupPath(side)} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		alias := &writeClaim{path: "another name", file: info}
		if !w.conflicts(alias) || !alias.conflicts(w) {
			t.Fatal("missed alias of", path)
		}
	}
}

func TestAUSeekAndProtection(t *testing.T) {
	raw := []byte(".snd")
	for _, v := range []uint32{40, 0xffffffff, 3, 8000, 1} {
		raw = be.AppendUint32(raw, v)
	}
	raw = append(raw, "title=Wind\n\x00\x00\x00\x00\x00"...)
	raw = append(raw, bytes.Repeat([]byte{0x80, 0, 0x40, 0}, 400)...)
	path := fixture(t, "au", raw)
	r, e := Read(path)
	if e != nil || r.Title != "Wind" || r.Millis != 100 || r.Rate != 8000 || r.Channels != 1 || r.Bits != 16 {
		t.Fatal(e, r.Summary)
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	d, e := OpenPCM(f)
	if e != nil || d.Len() != 800 || d.SetPosition(797) != nil {
		t.Fatal(e, d)
	}
	buf := make([]float32, 4)
	if n, e := d.Read(buf); n != 3 || e != nil || buf[0] != .5 || buf[1] != -1 || buf[2] != .5 {
		t.Fatal(n, e, buf)
	}
	// Multiple artists cannot fit a single AU annotation. Keep checking
	// the independent label's binding when the underlying audio changes.
	changed, _, e := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Ocean"}, "ARTIST": {"A", "B"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	raw[len(raw)-1]++
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Read(path); e == nil {
		t.Fatal("accepted mismatched external tags")
	}
	if _, _, e := Save(t.Context(), changed, Patch{Tags: Tags{"TITLE": {"Old"}}}, false); e == nil {
		t.Fatal("overwrote mismatched external tags")
	}
}
