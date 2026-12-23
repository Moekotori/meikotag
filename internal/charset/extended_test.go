package charset

import (
	"bytes"
	"strings"
	"testing"
)

func TestExtendedCharsets(t *testing.T) {
	t.Logf("%d encodings in %d groups", len(Names()), len(Groups()))
	for name, want := range map[string]string{
		"UTF-7": "中文+東京🌙", "IMAP UTF-7": "台北&日本語", "CESU-8": "音楽🌙𠮷", "mutf8": "음악🌙",
		"UCS-4-2143": "夜𠮷符", "UCS-4-3412": "早🌙符", "cp037": "Café", "CP1140": "€",
		"ISO-2022-CN": "中文 ABC 夜空", "ISO-2022-KR": "한글 음악", "tis620": "เพลง", "ISO-8859-11": "สวัสดี",
		"cp1361": "한국", "cp857": "İçin", "Mac Greek": "Αθήνα", "cp737": "Ελλάδα",
		"Mac Turkish": "İstanbul", "cp10001": "東京", "ISCII DE": "भारत", "IBM 273": "Grüße",
		"BOCU-1": "中文🌙", "SCSU": "中文🌙", "EUC-TW": "音樂", "HKSCS 2008": "香港",
		"ISO-2022-JP-2": "日本語", "ISO-2022-CN-EXT": "中文", "GSM 03.38": "@üΩ",
		"IBM 930": "日本語", "CP1125": "Україна", "cp28592": "Łódź", "cp28605": "€",
	} {
		codec := Codec(name)
		if codec == nil {
			continue
		}
		src := strings.Repeat(want+" ", 53)
		raw, err := codec.NewEncoder().String(src)
		if err != nil {
			t.Errorf("encode %s %v", name, err)
			continue
		}
		got, _, err := Decode([]byte(raw), name, 8192)
		if err != nil || string(got) != src {
			t.Errorf("decode %s %v len %d", name, err, len(got))
		}
	}
}

func TestUnusualSignatures(t *testing.T) {
	for _, tc := range []struct{ src, name, text string }{
		{"+/v8-+Ti1lhw-", "UTF-7", "中文"}, {"+/v9OLQ-", "UTF-7", "中"},
		{"\xed\xa0\xbc\xed\xbc\x99", "CESU-8", "🌙"},
		{"\xfe\xff\x00\x00\x4e\x2d\x00\x00", "UTF-32 3412", "中"},
		{"\x00\x00\xff\xfe\x00\x00\x2d\x4e", "UTF-32 2143", "中"},
		{"\x1b$)C\x0eGQ1[\x0f", "ISO-2022-KR", "한글"},
		{"\x1b$)A\x0eVPND\x0f", "ISO-2022-CN", "中文"},
		{"C++ +123 / Café", "UTF-8", "C++ +123 / Café"},
	} {
		v, f, e := Decode([]byte(tc.src), "", 100)
		if e != nil || f.Name != tc.name || string(v) != tc.text {
			t.Errorf("%q -> %s %q %v", tc.src, f.Name, v, e)
		}
	}
	for _, tc := range []struct{ name, src string }{{"UTF-7", "+2AA-"}, {"UTF-7", "+abcD-"}, {"IMAP UTF-7", "&AEE-"}, {"CESU-8", "\xed\xa0\x80"}, {"MUTF-8", "\xc0\x80"}, {"UTF-32 3412", "\xd8\x00\x00\x00"}, {"ISO-2022-CN", "\x1b$)A\x0e\x22\x0f"}, {"ISO-2022-KR", "\x0eGQ\x0f"}, {"TIS-620", "\xdc"}} {
		if got, _, err := Decode([]byte(tc.src), tc.name, 100); err == nil {
			t.Errorf("bad %s accepted as %q", tc.name, got)
		}
	}
	if c := Codec("CP857"); c != nil {
		if b, err := c.NewEncoder().Bytes([]byte("🎧")); err == nil || bytes.Contains(b, []byte("?")) {
			t.Fatal("lossy Windows conversion", b, err)
		}
	}
}
