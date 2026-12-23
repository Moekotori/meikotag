package media

import (
	"bytes"
	"os"
	"testing"
)

func TestSMAFCRC(t *testing.T) {
	for _, binary := range []bool{false, true} {
		b := portableFixture(t, "smaf")
		b[18] = 0x23
		suffix := bytes.Clone(b[21:])
		head := b[:21:21]
		if binary {
			data := []byte("ST\x00\x04TestZZ\x00\x04Keep")
			child := append(be.AppendUint32([]byte("Dch\x23"), uint32(len(data))), data...)
			head = append(head, be.AppendUint32([]byte("OPDA"), uint32(len(child)))...)
			head = append(head, child...)
		} else {
			note := []byte("ST:Test,ZZ:Keep,")
			be.PutUint32(head[12:], 5+uint32(len(note)))
			head = append(head, note...)
		}
		raw := append(head, suffix...)
		be.PutUint32(raw[4:], uint32(len(raw)-6))
		raw = be.AppendUint16(raw, ^smafCRC(0xffff, raw))
		r, e := Read(fixture(t, "mmf", raw))
		if e != nil || r.Title != "Test" {
			t.Fatal(e, r.Title)
		}
		p := Patch{Tags: Tags{"TITLE": {"铃声,空\\天"}, "COMPOSER": {"作曲"}}}
		out, rec, e := Save(t.Context(), r, p, true)
		if e != nil || out.ExternalTags() || out.Title != p.Tags.First("TITLE") || out.Tags.First("COMPOSER") != "作曲" {
			t.Fatal(e, out.Summary)
		}
		current, e := os.ReadFile(r.Path)
		if e != nil || be.Uint16(current[len(current)-2:]) != ^smafCRC(0xffff, current[:len(current)-2]) || !bytes.Contains(current, []byte("Keep")) || !bytes.HasSuffix(current[:len(current)-2], suffix) {
			t.Fatal("checksum or preservation", e)
		}
		if _, e = Restore(rec); e != nil {
			t.Fatal(e)
		}
		raw[len(raw)-1]++
		r, e = Read(fixture(t, "mmf", raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = Save(t.Context(), r, p, true); e == nil {
			t.Fatal("invalid CRC accepted")
		}
		current, e = os.ReadFile(r.Path)
		if e != nil || !bytes.Equal(current, raw) {
			t.Fatal("invalid file changed")
		}
	}
}
