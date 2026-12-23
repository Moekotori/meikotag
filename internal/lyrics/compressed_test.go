package lyrics

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"meikotag/internal/charset"
)

func TestCompressedDocuments(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, raw []byte) string {
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	pack := func(raw []byte) []byte {
		var buf bytes.Buffer
		g := gzip.NewWriter(&buf)
		if _, e := g.Write(raw); e != nil {
			t.Fatal(e)
		}
		if e := g.Close(); e != nil {
			t.Fatal(e)
		}
		return buf.Bytes()
	}
	archive := func(raw []byte, names ...string) []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, name := range names {
			w, e := z.Create(name)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write(raw); e != nil {
				t.Fatal(e)
			}
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return buf.Bytes()
	}
	want := "[00:12.34]한글"
	raw, e := charset.Codec("ISO-2022-KR").NewEncoder().Bytes([]byte(want))
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{write("song.trans.LRC.GZ", pack(raw)), write("song.trans.lrc.zip", archive(raw, "song.lrc"))} {
		doc, e := Open(path, "")
		if e != nil || doc.Text != want || doc.Encoding != "ISO-2022-KR" || !Supported(path) || Writable(path) || Export(path, want) == nil ||
			Stem(path) != filepath.Join(dir, "song.trans") || Companion(path) != Trans || !slices.Contains(SidecarBases(filepath.Base(path)), "song") {
			t.Fatal(path, e, doc)
		}
	}
	bz, _ := hex.DecodeString("425a68393141592653597d2778e70000041b8000017010000a02000c002000310030219341a08566917839bf1772453850907d2778e7")
	p := write("song.rlrc.bz2", bz)
	if doc, e := Open(p, ""); e != nil || doc.Text != "[00:00.12]test" || Companion(p) != Roman {
		t.Fatal(doc, e)
	}
	if paths := FindSidecars(t.Context(), filepath.Join(dir, "song.flac")); len(paths) != 3 {
		t.Fatal(paths)
	}
	m := midiSample(480, []byte("\x00\xff\x05\x03春\x83\x60\xff\x05\x03天"))
	for _, path := range []string{write("set.miz", pack(m)), write("set.smf", m), write("set.kar.gz", pack(m))} {
		doc, e := Open(path, "")
		if e != nil || !Supported(path) || Writable(path) || !strings.Contains(doc.Text, "春") {
			t.Fatal(path, doc, e)
		}
	}
	if Supported("backup.gz") || Supported("cover.png.zip") || Supported("set.gz.gz") {
		t.Fatal("unrelated archive")
	}
	for name, b := range map[string][]byte{
		"bad.lrc.gz": append(pack(raw), pack(raw)...), "bad.lrc.zip": archive(raw, "../song.lrc"),
		"other.lrc.zip": archive(raw, "file.mp3"), "many.lrc.zip": archive(raw, "1.lrc", "2.lrc"),
		"too-big.txt.gz": pack(bytes.Repeat([]byte{'a'}, MaxBytes+1)), "bad.ttml.bz2": bz[:len(bz)-2],
	} {
		if _, e := Open(write(name, b), ""); e == nil {
			t.Error("accepted", name)
		}
	}
}
