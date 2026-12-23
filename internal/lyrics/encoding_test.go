package lyrics

import (
	"golang.org/x/text/encoding/unicode"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnmarkedUnicodeLyrics(t *testing.T) {
	const raw = `<?xml version="1.0" encoding='UTF-16'?><tt><body><p begin="1s" end="2s" data-end="test">朝🌇</p></body></tt>`
	for _, endian := range []unicode.Endianness{unicode.LittleEndian, unicode.BigEndian} {
		data, e := unicode.UTF16(endian, unicode.IgnoreBOM).NewEncoder().Bytes([]byte(raw))
		doc, err := Decode(data, "")
		if e != nil || err != nil || doc.Text != raw {
			t.Fatal(e, err, doc)
		}
		out, e := Shift(doc.Text, 100)
		if e != nil || !strings.Contains(out, `data-end="test"`) {
			t.Fatal(out, e)
		}
		path := filepath.Join(t.TempDir(), "sample.ttml")
		if e := Export(path, out); e != nil {
			t.Fatal(e)
		}
		v, e := os.ReadFile(path)
		if e != nil || string(v) != strings.Replace(out, "UTF-16", "UTF-8", 1) {
			t.Fatal(e, string(v))
		}
	}
	for _, tc := range []struct{ name, src, text string }{
		{"EUC-KR", "\xc7\xd1", "한"}, {"EUC-JP", "\xa4\xa2", "あ"}, {"Windows-1251", "\xcc\xe8\xf0", "Мир"}, {"Windows-1252", "\x80", "€"},
	} {
		d, e := Decode([]byte(tc.src), tc.name)
		if e != nil || d.Text != tc.text {
			t.Fatal(e, d)
		}
	}
	if _, err := Decode([]byte("abc\x00d\x00e\x00"), ""); err == nil {
		t.Fatal("binary accepted")
	}
}

func TestShortLyricAlternatives(t *testing.T) {
	// B8 A1 BF E4 is valid in both GB18030 and Big5.
	raw := []byte("[00:01.00]\xb8\xa1\xbf\xe4")
	doc, err := Decode(raw, "")
	if err != nil || doc.Alternative == nil || doc.Encoding != "GB18030" || doc.Alternative.Encoding != "Big5" || doc.Alternative.Text != "[00:01.00]腹蹂" {
		t.Fatal(err, doc)
	}
	forced, err := Decode(raw, "Big5")
	if err != nil || forced.Alternative != nil || forced.Text != doc.Alternative.Text {
		t.Fatal(err, forced)
	}
}
