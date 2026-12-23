package charset

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCatalogAndAliases(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range Names() {
		if seen[name] || Codec(name) == nil {
			t.Fatal(name)
		}
		seen[name] = true
		want := "Track 01"
		if name == "TDS 565" {
			// Turkmen ISO-IR-230 assigns the ASCII c position to ç.
			want = "Türkmen 01"
			if _, e := Codec(name).NewEncoder().String("Track 01"); e == nil {
				t.Fatal(name, "accepted unsupported Latin c")
			}
		}
		if name == "IBM 803" || name == "IBM 4899" {
			// Hebrew EBCDIC replaces lowercase Latin letters with Hebrew.
			want = "TRACK 01 שיר"
			if _, e := Codec(name).NewEncoder().String("Track 01"); e == nil {
				t.Fatal(name, "accepted unsupported lowercase")
			}
		}
		raw, e := Codec(name).NewEncoder().String(want)
		b, f, err := Decode([]byte(raw), name, 100)
		if e != nil || err != nil || string(b) != want || f.Name != name {
			t.Fatal(name, e, err, f, string(b))
		}
	}
	for label, name := range map[string]string{"gb2312": "GBK", "cp932": "Shift JIS", "Shift_JIS": "Shift JIS", "cp949": "EUC-KR", "CP950": "Big5", "ISO_8859-1": "Latin-1", "UTF-32BE": "UTF-32 BE", "cp1256": "Windows-1256", "macintosh": "Mac Roman", "ibm866": "CP866"} {
		if lookup(label).name != name {
			t.Fatal(label, lookup(label))
		}
	}
}

func TestLegacyDetection(t *testing.T) {
	for _, tc := range []struct{ name, s string }{
		{"GB18030", "旧歌 夜空 春风 音乐 歌词 你好世界"},
		{"GB18030", "夜空"}, {"GB18030", "中文测试"}, {"GB18030", "星空𠮷🌙"},
		{"GB18030", "凤凰传奇"}, {"GB18030", "青花瓷"},
		{"Big5", "中文"}, {"Big5", "繁體中文測試"}, {"Big5", "音樂與風"}, {"Big5", "臺灣的舊歌曲"},
		{"Shift JIS", "君の名は。夜に駆ける"}, {"Shift JIS", "こんにちは世界"},
		{"EUC-JP", "日本語の歌詞 ありがとう"},
		{"EUC-KR", "안녕하세요 세계"}, {"EUC-KR", "사랑해요"}, {"EUC-KR", "봄날"}, {"EUC-KR", "비가 오는 날엔"},
		{"ISO-2022-JP", "春の風"}, {"HZ-GB-2312", "夜空"},
		{"Windows-1252", "Café déjà vu – Björk"}, {"Windows-1252", "Björk"},
		{"Windows-1251", "Привет мир"}, {"KOI8-R", "Привет мир"}, {"CP866", "Привет мир"},
	} {
		t.Run(tc.name+"/"+tc.s, func(t *testing.T) {
			want := "[00:01.00]" + tc.s + "\r\n"
			raw, e := Codec(tc.name).NewEncoder().String(want)
			if e != nil {
				t.Fatal(e)
			}
			b, f, e := Decode([]byte(raw), "", 4096)
			if e != nil || string(b) != want {
				t.Errorf("%s -> %s %q %v", tc.name, f.Name, b, e)
			}
		})
	}
}

func TestUnicodeDetectionAndStrictness(t *testing.T) {
	for name, bom := range map[string]string{"UTF-8": "\xef\xbb\xbf", "UTF-16 LE": "\xff\xfe", "UTF-16 BE": "\xfe\xff", "UTF-32 LE": "\xff\xfe\x00\x00", "UTF-32 BE": "\x00\x00\xfe\xff"} {
		want := "[00:04.52]水🌊"
		raw, err := Codec(name).NewEncoder().String(want)
		if err != nil {
			t.Fatal(err)
		}
		for _, prefix := range []string{"", bom} {
			b, f, e := Decode([]byte(prefix+raw), "", 128)
			if e != nil || string(b) != want || f.Name != name || f.BOM != len(prefix) {
				t.Fatal(e, f, name, string(b))
			}
		}
	}
	for _, in := range []string{"\xef\xbb\xbf\xfe", "\xff\xfe\x00\xd8", "\x00\x00\xfe\xff\x00\x11\x00\x00", "\xff\xfe\x00\x00\x12", "a\x00bc", "\x00\x00\x00\x00", "abc\x00d\x00e\x00"} {
		if b, f, e := Decode([]byte(in), "", 128); e == nil {
			t.Errorf("accepted broken data % x as %q %s", in, b, f.Name)
		}
	}
	if _, _, e := Decode([]byte("\xe9\xe9\xe9"), "cp1252", 5); !errors.Is(e, ErrTooLarge) {
		t.Fatal(e)
	}
	if _, _, e := Decode([]byte("xyz"), "x-unknown", 12); !errors.Is(e, ErrUnknown) {
		t.Fatal(e)
	}
	if _, _, e := Decode([]byte("\x81"), "shift_jis", 12); e == nil {
		t.Fatal("decoder substitution")
	}
}

func TestUnicodeHintsAndBinaryGuard(t *testing.T) {
	for _, tc := range []struct{ hint, raw, want string }{
		{"utf-16", "\xfe\xff\x59\x1c", "夜"},
		{"UCS-4", "\xff\xfe\x00\x00\x1c\x59\x00\x00", "夜"},
		{"UTF8-BOM", "\xef\xbb\xbfText", "Text"},
		{"US-ASCII", "English", "English"},
	} {
		b, _, err := Decode([]byte(tc.raw), tc.hint, 100)
		if err != nil || string(b) != tc.want {
			t.Fatal(tc.hint, err, string(b))
		}
	}
	for _, tc := range []struct{ hint, raw string }{
		{"utf-16", "abcd"}, {"utf32", "\xff\xfe\x1c\x59"},
		{"", "\x01\x02\x03\x04"}, {"", "RIFF\x02\xff\xff\xff"},
		{"us-ascii", "茶"}, {"CP1252", "\x04\xe9"},
	} {
		if _, _, err := Decode([]byte(tc.raw), tc.hint, 100); err == nil {
			t.Fatal(tc.hint, tc.raw)
		}
	}
}

func TestDeclaredEncodings(t *testing.T) {
	for _, s := range []string{
		"<?xml version=\"1.0\" encoding='CP1253'?><tt>Τραγούδι</tt>",
		"<SAMI>\n<HEAD><META HTTP-EQUIV='Content-Type' content='text/html; charset=CP1253'></HEAD><BODY>Τραγούδι</BODY></SAMI>",
		"#EXTM3U\r\n#EXTENC:CP1253\r\nΤραγούδι.au\r\n",
	} {
		raw, _ := Codec("Windows-1253").NewEncoder().String(s)
		got, f, e := Decode([]byte(raw), "", 1024)
		if e != nil || f.Name != "Windows-1253" || !bytes.Equal(got, []byte(s)) {
			t.Fatal(f, e, string(got))
		}
		if s[0] == '<' && UTF8Header(s) != strings.Replace(s, "CP1253", "UTF-8", 1) {
			t.Fatal(UTF8Header(s))
		}
	}
}

func TestShortLegacyTitles(t *testing.T) {
	for _, tc := range []struct{ encoding, title string }{
		{"GB18030", "兰亭序"}, {"GB18030", "浮夸"}, {"Big5", "彩虹"}, {"Big5", "旋木"},
		{"GB18030", "海阔天空"}, {"Big5", "半島鐵盒"}, {"Shift JIS", "残響散歌"},
	} {
		want := "[00:01.00]" + tc.title + "\r\n"
		raw, err := Codec(tc.encoding).NewEncoder().String(want)
		if err != nil {
			t.Fatal(err)
		}
		got, f, err := Decode([]byte(raw), "", 4096)
		if err != nil || string(got) != want {
			t.Errorf("%s %s -> %s %q %v", tc.encoding, tc.title, f.Name, got, err)
		}
	}
}
