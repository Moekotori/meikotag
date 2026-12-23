package media

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"meikotag/internal/charset"
)

func oldBytes(t *testing.T, name, s string) []byte {
	t.Helper()
	b, e := charset.Codec(name).NewEncoder().Bytes([]byte(s))
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestUnusualTagBytes(t *testing.T) {
	for _, name := range []string{"UTF-16 BE", "UTF-16 LE", "UTF-32 2143", "UTF-32 3412", "UTF-32 LE", "UTF-32 BE"} {
		padded := append(oldBytes(t, name, "\ufeff夜空🌙A"), make([]byte, 7)...)
		if got := fixedField(padded); got != "夜空🌙A" {
			t.Fatal(name, got)
		}
		if got := id3Bytes(0, padded); got != "夜空🌙A" {
			t.Fatal(name, got)
		}
	}
	for _, name := range []string{"UTF-7", "SCSU", "BOCU-1"} {
		if charset.Codec(name) == nil {
			continue
		}
		raw := oldBytes(t, name, "\ufeff夜空🌙")
		if got := id3Bytes(0, raw); got != "夜空🌙" {
			t.Errorf("%s %q", name, got)
		}
		if got, e := commentText(raw); got != "夜空🌙" || e != nil {
			t.Errorf("%s %q %v", name, got, e)
		}
	}
}

func TestLegacyMPEGMetadata(t *testing.T) {
	for _, tc := range []struct{ name, title string }{
		{"GBK", "你好世界"}, {"Big5", "繁體音樂"}, {"EUC-KR", "안녕하세요"}, {"Shift JIS", "君の名は"}, {"Windows-1251", "Привет мир"}, {"Latin-1", "Björk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tail := make([]byte, 128)
			copy(tail, "TAG")
			copy(tail[3:], oldBytes(t, tc.name, tc.title))
			copy(tail[33:], "Original artist")
			copy(tail[93:], "1999")
			copy(tail[97:], "old notes")
			tail[126], tail[127] = 7, 17
			raw := append(mp3Fixture(32768), tail...)
			path := fixture(t, "mp3", raw)
			s, e := Probe(path)
			if e != nil || s.Title != tc.title {
				t.Fatal(e, s.Title)
			}
			r, e := Read(path)
			if e != nil || r.Title != s.Title || r.Tags.First("DATE") != "1999" || r.Tags.First("TRACKNUMBER") != "7" || r.Tags.First("GENRE") != "Rock" {
				t.Fatal(e, r.Tags)
			}
			r, rec, e := Save(t.Context(), r, Patch{Tags: Tags{"LYRICS": {"[00:01.00]夜空"}}}, true)
			if e != nil || r.Title != tc.title {
				t.Fatal(e, r.Tags)
			}
			now, _ := os.ReadFile(path)
			if !bytes.HasSuffix(now, raw) {
				t.Fatal("tail or audio changed")
			}
			if _, e = Restore(rec); e != nil {
				t.Fatal(e)
			}
			restored, _ := os.ReadFile(path)
			if !bytes.Equal(restored, raw) {
				t.Fatal("restore")
			}
			r, e = Read(path)
			if e != nil {
				t.Fatal(e)
			}
			r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {strings.Repeat("長", 32)}, "TRACKNUMBER": {"13"}, "COMMENT": nil}}, false)
			if e != nil || r.Title != strings.Repeat("長", 32) || r.Tags.First("TRACKNUMBER") != "13" || r.Tags.First("COMMENT") != "" {
				t.Fatal(e, r.Tags)
			}
			r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": nil}}, false)
			if e != nil || r.Title != "" {
				t.Fatal(e, r.Tags)
			}
		})
	}
}

func TestMislabelledID3AndFrameOrder(t *testing.T) {
	var frames []byte
	add := func(id string, body []byte) {
		frames = append(frames, id...)
		frames = append(frames, syncBytes(len(body))...)
		frames = append(frames, 0, 0)
		frames = append(frames, body...)
	}
	add("TIT2", append([]byte{0}, oldBytes(t, "GBK", "中文测试")...))
	add("TALB", append([]byte{3}, oldBytes(t, "Shift JIS", "君の名は")...))
	add("TPE1", append(append([]byte{0}, oldBytes(t, "Big5", "臺灣音樂")...), []byte("\x00Björk")...))
	add("USLT", append([]byte("\x01jpn\xfe\xff\x00\x00"), oldBytes(t, "UTF-16 BE", "[00:01.00]空🌊")...))
	add("TXXX", append([]byte("\x01\xfe\xff\x00X\x00\x00"), oldBytes(t, "UTF-16 BE", "日本語")...))
	head := append([]byte("ID3\x04\x00\x00"), syncBytes(len(frames))...)
	path := fixture(t, "mp3", append(append(head, frames...), mp3Fixture(32768)...))
	r, e := Read(path)
	if e != nil || r.Title != "中文测试" || r.Album != "君の名は" || r.Artist != "臺灣音樂 / Björk" || r.Tags.First("LYRICS") != "[00:01.00]空🌊" || r.Tags.First("X") != "日本語" {
		t.Fatal(e, r.Tags)
	}
	s, e := Probe(path)
	if e != nil || s.Title != r.Title || s.Album != r.Album || s.Artist != r.Artist {
		t.Fatal(e, s)
	}
	fields, e := TextFields(s)
	if e != nil || fields.First("TITLE") != r.Title || fields.First("X") != "日本語" {
		t.Fatal(e, fields)
	}
	_, _, e = Save(t.Context(), r, Patch{Tags: Tags{"DATE": {"2026"}}}, true)
	raw, _ := os.ReadFile(path)
	if e != nil || !bytes.Contains(raw, frames) {
		t.Fatal(e, "unrelated edit rewrote an old frame")
	}
}

func TestOldCommentAndInfo(t *testing.T) {
	const title = "夜空的星"
	val := oldBytes(t, "GBK", title)
	b := flacFixture()
	c := le.AppendUint32(make([]byte, 4), 1)
	c = le.AppendUint32(c, uint32(len(val)+6))
	c = append(append(c, "TITLE="...), val...)
	block, _ := flacBlock(4, c)
	path := fixture(t, "flac", append(append(bytes.Clone(b[:42]), block...), b[42:]...))
	r, e := Read(path)
	if e != nil || r.Title != title || !r.flac {
		t.Fatal(e, r.Title)
	}
	after, _, e := Save(t.Context(), r, Patch{Tags: Tags{"ARTIST": {"人"}}}, true)
	raw, _ := os.ReadFile(path)
	if e != nil || after.Title != title || !bytes.Contains(raw, val) {
		t.Fatal(e, after.Tags)
	}
	for _, pair := range [][2]string{{"UTF-16 LE", "\xff\xfe"}, {"UTF-16 BE", "\xfe\xff"}, {"UTF-32 LE", "\xff\xfe\x00\x00"}, {"UTF-32 BE", "\x00\x00\xfe\xff"}} {
		field := make([]byte, 256)
		copy(field, pair[1])
		copy(field[len(pair[1]):], oldBytes(t, pair[0], "A🌊B"))
		if got := legacy(field); got != "A🌊B" {
			t.Errorf("%s %q", pair[0], got)
		}
		if got := id3Bytes(0, field); got != "A🌊B" {
			t.Errorf("wrong ID3 flag %s %q", pair[0], got)
		}
		clear(field)
		copy(field, oldBytes(t, pair[0], "Live at Tokyo 🌊"))
		if got := legacy(field); got != "Live at Tokyo 🌊" {
			t.Errorf("unmarked %s %q", pair[0], got)
		}
	}
}
