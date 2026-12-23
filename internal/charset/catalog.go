// Package charset handles byte encodings only. Callers own file formats,
// size budgets, normalization and any decision to re-encode a document.
package charset

import (
	"strings"
	"sync"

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
		{"UTF-32 2143", unusualOrder([4]int{1, 0, 3, 2}), "ucs42143"},
		{"UTF-32 3412", unusualOrder([4]int{2, 3, 0, 1}), "ucs43412"},
		{"CESU-8", surrogateCodec(false), "cscesu8"},
		{"Java MUTF-8", surrogateCodec(true), "mutf8 modifiedutf8 javamodifiedutf8"},
		{"UTF-7", shiftedCodec(false), "cp65000 unicode11utf7"},
		{"IMAP UTF-7", shiftedCodec(true), "imap4utf7 utf7imap modifiedutf7"},
	}},
	{"中文、日文与韩文", []entry{
		{"GB18030", simplifiedchinese.GB18030, "cp54936"},
		{"GB18030-2000", gbEdition(2000), "gb18030:2000"},
		{"GB18030-2005", gbEdition(2005), "gb18030:2005"},
		{"GB18030-2022", gbEdition(2022), "gb18030:2022"},
		{"GBK", simplifiedchinese.GBK, "gb2312 gb231280 gbk80 cp936 windows936 ms936 xgbk euccn cp51936 csgb2312 chinese"},
		{"Big5", traditionalchinese.Big5, "cp950 windows950 big5hkscs cnbig5"},
		{"Shift JIS", japanese.ShiftJIS, "sjis xsjis cp932 ms932 windows31j windows932 csshiftjis sjiswin mskanji"},
		{"EUC-JP", japanese.EUCJP, "ujis cseucpkdfmtjapanese xeucjp cp51932"},
		{"EUC-KR", korean.EUCKR, "cp949 windows949 ksc5601 ksc56011987 ksx1001 uhc"},
		{"ISO-2022-JP", japanese.ISO2022JP, "csiso2022jp cp50220"},
		{"ISO-2022-KR", designatedCodec('C', korean.EUCKR), "csiso2022kr cp50225"},
		{"ISO-2022-CN", designatedCodec('A', simplifiedchinese.GBK), "csiso2022cn cp50227"},
		{"HZ-GB-2312", simplifiedchinese.HZGB2312, "hz cp52936"},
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
		{"TIS-620", thaiCodec(false), "tis6202533"},
	}},
	{"ASCII 与 ISO 8859", []entry{
		{"US-ASCII", asciiCodec, "ascii ansix341968 iso646us cp20127"},
		{"Latin-1", charmap.ISO8859_1, "iso88591 iso885911987 isoir100 l1 cp28591 ibm819 cp819 csisolatin1"},
		{"ISO-8859-2", charmap.ISO8859_2, "latin2 isoir101 cp28592"},
		{"ISO-8859-3", charmap.ISO8859_3, "latin3 isoir109 cp28593"},
		{"ISO-8859-4", charmap.ISO8859_4, "latin4 isoir110 cp28594"},
		{"ISO-8859-5", charmap.ISO8859_5, "cyrillic isoir144 cp28595"},
		{"ISO-8859-6", charmap.ISO8859_6, "arabic isoir127 cp28596"},
		{"ISO-8859-7", charmap.ISO8859_7, "greek isoir126 cp28597"},
		{"ISO-8859-8", charmap.ISO8859_8, "hebrew iso88598i isoir138 cp28598 cp38598"},
		{"ISO-8859-9", charmap.ISO8859_9, "latin5 isoir148 cp28599"},
		{"ISO-8859-10", charmap.ISO8859_10, "latin6 isoir157"},
		{"ISO-8859-11", thaiCodec(true), "isoir166"},
		{"ISO-8859-13", charmap.ISO8859_13, "latin7 isoir179 cp28603"},
		{"ISO-8859-14", charmap.ISO8859_14, "latin8 isoir199"},
		{"ISO-8859-15", charmap.ISO8859_15, "latin9 isoir203 cp28605"},
		{"ISO-8859-16", charmap.ISO8859_16, "latin10 isoir226"},
	}},
	{"DOS、Mac 与 KOI8", []entry{
		{"KOI8-R", charmap.KOI8R, "koi8 cp20866"},
		{"KOI8-U", charmap.KOI8U, "cp21866"},
		{"Mac Roman", charmap.Macintosh, "mac macintosh cp10000 xmacroman"},
		{"Mac Cyrillic", charmap.MacintoshCyrillic, "xmaccyrillic cp10007"},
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
		{"x-user-defined", charmap.XUserDefined, ""},
	}},
	{"东南亚与早期东亚编码", []entry{
		{"VISCII", singleByte("VISCII"), "viscii111 csviscii"},
		{"TCVN-5712", singleByte("TCVN"), "tcvn tcvn57121 tcvn571211993"},
		{"MuleLao-1", singleByte("MULELAO-1"), ""},
		{"CP1161", singleByte("CP1161"), "ibm1161"},
		{"CP1163", singleByte("CP1163"), "ibm1163"},
		{"JIS X 0201", singleByte("JISX0201-1976"), "x0201 cshalfwidthkatakana"},
		{"ISO 646-JP", singleByte("ISO-IR-14"), "isoir14 jp jisc62201969ro"},
		{"ISO 646-CN", singleByte("CN"), "cn gb1988 isoir57"},
	}},
	{"中亚与高加索编码", []entry{
		{"KOI8-RU", singleByte("KOI8-RU"), ""},
		{"KOI8-T", singleByte("KOI8-T"), ""},
		{"PT154", singleByte("CP154"), "cp154 ptcp154 cyrillicasian csptcp154"},
		{"KZ-1048", singleByte("KZ-1048"), "rk1048 strk10482002 cskz1048"},
		{"TDS 565", singleByte("ISO-IR-230"), "isoir230"},
		{"ARMSCII-8", singleByte("ARMSCII-8"), ""},
		{"Georgian Academy", singleByte("GEORGIAN-ACADEMY"), ""},
		{"Georgian PS", singleByte("GEORGIAN-PS"), ""},
	}},
	{"旧式工作站与其他代码页", []entry{
		{"HP Roman8", singleByte("HP-ROMAN8"), "roman8 r8 cshproman8"},
		{"NeXTSTEP", singleByte("NEXTSTEP"), ""},
		{"Atari ST", singleByte("ATARI"), "atari"},
		{"RISC OS Latin1", singleByte("RISCOS-LATIN1"), ""},
		{"CP853", singleByte("CP853"), "ibm853"},
		{"CP1046", singleByte("CP1046"), "ibm1046"},
		{"IBM 282", singleByte("IBM-282"), "cp282"},
		{"IBM 425", singleByte("IBM-425"), "cp425"},
		{"IBM 1165", singleByte("IBM-1165"), "cp1165"},
		{"IBM 1166", singleByte("CP1166"), "cp1166"},
	}},
	{"IBM EBCDIC", []entry{
		{"CP037", charmap.CodePage037, "ibm037 ibm37 cp37 ebcdiccpus"},
		{"CP1047", charmap.CodePage1047, "ibm1047"},
		{"CP1140", charmap.CodePage1140, "ibm1140 ibm01140"},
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

func index(groups []section) map[string]entry {
	m := make(map[string]entry)
	for _, group := range groups {
		for _, c := range group.entries {
			m[c.name], m[key(c.name)] = c, c
			for alias := range strings.FieldsSeq(c.aliases) {
				m[key(alias)] = c
			}
		}
	}
	return m
}

var entries = index(catalog)
var extras = sync.OnceValue(platformCatalog)
var extraEntries = sync.OnceValue(func() map[string]entry { return index(extras()) })

func lookup(name string) entry {
	if c, ok := entries[name]; ok {
		return c
	}
	k := key(name)
	if c, ok := entries[k]; ok {
		return c
	}
	if k == "" {
		return entry{}
	}
	if k[0] >= '0' && k[0] <= '9' {
		k = "cp" + k
		if c, ok := entries[k]; ok {
			return c
		}
	}
	return extraEntries()[k]
}

func Codec(name string) encoding.Encoding { return lookup(name).codec }

type Group struct {
	Title string
	Names []string
}

func Groups() []Group {
	groups := make([]Group, 0, len(catalog)+len(extras()))
	for _, sections := range [][]section{catalog, extras()} {
		for _, part := range sections {
			group := Group{Title: part.title, Names: make([]string, len(part.entries))}
			for i, item := range part.entries {
				group.Names[i] = item.name
			}
			groups = append(groups, group)
		}
	}
	return groups
}

func Names() []string {
	var names []string
	for _, sections := range [][]section{catalog, extras()} {
		for _, part := range sections {
			for _, item := range part.entries {
				names = append(names, item.name)
			}
		}
	}
	return names
}
