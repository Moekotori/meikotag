// Package charset handles byte encodings only. Callers own file formats,
// size budgets, normalization and any decision to re-encode a document.
package charset

import (
	"strings"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

type entry struct {
	name    string
	codec   encoding.Encoding
	aliases string
}

type section struct {
	title   string
	entries []entry
}

var asciiCodec, _ = ianaindex.IANA.Encoding("US-ASCII")

// Keep the IANA Latin-1 mapping separate from the Windows web mapping.
// In particular bytes 80–9F must survive a reversible ID3 repair.
var catalog = []section{
	{"Unicode", []entry{
		{"UTF-8", unicode.UTF8, "cp65001 utf8sig utf8bom utf8withbom"},
		{"UTF-16 LE", unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), "ucs2le cp1200"},
		{"UTF-16 BE", unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), "ucs2be cp1201"},
		{"UTF-32 LE", utf32.UTF32(utf32.LittleEndian, utf32.IgnoreBOM), "ucs4le cp12000"},
		{"UTF-32 BE", utf32.UTF32(utf32.BigEndian, utf32.IgnoreBOM), "ucs4be cp12001"},
	}},
	{"中文、日文与韩文", []entry{
		{"GB18030", simplifiedchinese.GB18030, "cp54936"},
		{"GBK", simplifiedchinese.GBK, "gb2312 gb231280 gbk80 cp936 windows936 ms936 xgbk"},
		{"Big5", traditionalchinese.Big5, "cp950 windows950 big5hkscs cnbig5"},
		{"Shift JIS", japanese.ShiftJIS, "sjis xsjis cp932 ms932 windows31j windows932 csshiftjis sjiswin mskanji"},
		{"EUC-JP", japanese.EUCJP, "ujis cseucpkdfmtjapanese xeucjp"},
		{"EUC-KR", korean.EUCKR, "cp949 windows949 ksc5601 ksc56011987 ksx1001 uhc"},
		{"ISO-2022-JP", japanese.ISO2022JP, "csiso2022jp"},
		{"HZ-GB-2312", simplifiedchinese.HZGB2312, "hz"},
	}},
	{"Windows", []entry{
		{"Windows-1252", charmap.Windows1252, "cp1252 msansi"},
		{"Windows-1251", charmap.Windows1251, "cp1251"},
		{"Windows-1250", charmap.Windows1250, "cp1250"},
		{"Windows-1253", charmap.Windows1253, "cp1253"},
		{"Windows-1254", charmap.Windows1254, "cp1254"},
		{"Windows-1255", charmap.Windows1255, "cp1255"},
		{"Windows-1256", charmap.Windows1256, "cp1256"},
		{"Windows-1257", charmap.Windows1257, "cp1257"},
		{"Windows-1258", charmap.Windows1258, "cp1258"},
		{"Windows-874", charmap.Windows874, "cp874"},
	}},
	{"ASCII 与 ISO 8859", []entry{
		{"US-ASCII", asciiCodec, "ascii ansix341968 iso646us"},
		{"Latin-1", charmap.ISO8859_1, "iso88591 iso885911987 isoir100 l1"},
		{"ISO-8859-2", charmap.ISO8859_2, "latin2"},
		{"ISO-8859-3", charmap.ISO8859_3, "latin3"},
		{"ISO-8859-4", charmap.ISO8859_4, "latin4"},
		{"ISO-8859-5", charmap.ISO8859_5, "cyrillic"},
		{"ISO-8859-6", charmap.ISO8859_6, "arabic"},
		{"ISO-8859-7", charmap.ISO8859_7, "greek"},
		{"ISO-8859-8", charmap.ISO8859_8, "hebrew iso88598i"},
		{"ISO-8859-9", charmap.ISO8859_9, "latin5"},
		{"ISO-8859-10", charmap.ISO8859_10, "latin6"},
		{"ISO-8859-13", charmap.ISO8859_13, "latin7"},
		{"ISO-8859-14", charmap.ISO8859_14, "latin8"},
		{"ISO-8859-15", charmap.ISO8859_15, "latin9"},
		{"ISO-8859-16", charmap.ISO8859_16, "latin10"},
	}},
	{"DOS、Mac 与 KOI8", []entry{
		{"KOI8-R", charmap.KOI8R, "koi8"},
		{"KOI8-U", charmap.KOI8U, ""},
		{"Mac Roman", charmap.Macintosh, "mac macintosh"},
		{"Mac Cyrillic", charmap.MacintoshCyrillic, "xmaccyrillic"},
		{"CP437", charmap.CodePage437, "ibm437"},
		{"CP850", charmap.CodePage850, "ibm850"},
		{"CP852", charmap.CodePage852, "ibm852"},
		{"CP855", charmap.CodePage855, "ibm855"},
		{"CP858", charmap.CodePage858, "ibm858"},
		{"CP860", charmap.CodePage860, "ibm860"},
		{"CP862", charmap.CodePage862, "ibm862"},
		{"CP863", charmap.CodePage863, "ibm863"},
		{"CP865", charmap.CodePage865, "ibm865"},
		{"CP866", charmap.CodePage866, "ibm866 dos866"},
	}},
}

func key(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || r == '-' || r == '_' || r == '.':
			return -1
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

var entries = func() map[string]entry {
	m := make(map[string]entry)
	for _, group := range catalog {
		for _, c := range group.entries {
			m[c.name], m[key(c.name)] = c, c
			for alias := range strings.FieldsSeq(c.aliases) {
				m[alias] = c
			}
		}
	}
	return m
}()

func lookup(name string) entry {
	if c, ok := entries[name]; ok {
		return c
	}
	return entries[key(name)]
}

func Codec(name string) encoding.Encoding { return lookup(name).codec }

type Group struct {
	Title string
	Names []string
}

func Groups() []Group {
	groups := make([]Group, len(catalog))
	for i, group := range catalog {
		groups[i].Title = group.title
		for _, item := range group.entries {
			groups[i].Names = append(groups[i].Names, item.name)
		}
	}
	return groups
}

func Names() []string {
	var names []string
	for _, group := range catalog {
		for _, item := range group.entries {
			names = append(names, item.name)
		}
	}
	return names
}
