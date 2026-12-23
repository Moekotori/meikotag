package charset

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows NLS supplies legacy pages that x/text doesn't implement. Probe
// only known text code pages and only on first use of the extended catalog.
var (
	kernel     = windows.NewLazySystemDLL("kernel32.dll")
	isCodePage = kernel.NewProc("IsValidCodePage")
	fromWide   = kernel.NewProc("WideCharToMultiByte")
)

type systemPage uint32

func (cp systemPage) decode(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 64<<20 {
		return nil, ErrTooLarge
	}
	flags := uint32(8) // MB_ERR_INVALID_CHARS
	if cp >= 50220 && cp <= 50229 || cp >= 57002 && cp <= 57011 {
		flags = 0
	}
	n, err := windows.MultiByteToWideChar(uint32(cp), flags, &raw[0], int32(len(raw)), nil, 0)
	if err == windows.ERROR_INVALID_FLAGS {
		flags = 0
		n, err = windows.MultiByteToWideChar(uint32(cp), flags, &raw[0], int32(len(raw)), nil, 0)
	}
	if n <= 0 || err != nil || n > 32<<20 {
		return nil, ErrInvalid
	}
	u := make([]uint16, n)
	if got, e := windows.MultiByteToWideChar(uint32(cp), flags, &raw[0], int32(len(raw)), &u[0], n); e != nil || got != n {
		return nil, ErrInvalid
	}
	// Pages without strict decoding may otherwise silently drop damaged
	// input. Only accept bytes reproducible by the system encoder.
	if flags == 0 {
		back, e := cp.encodeUnits(u)
		if e != nil || !bytes.Equal(back, raw) {
			return nil, ErrInvalid
		}
	}
	return fromUTF16(u)
}

func fromUTF16(u []uint16) ([]byte, error) {
	out := make([]byte, 0, len(u))
	for i := 0; i < len(u); i++ {
		r := rune(u[i])
		if utf16.IsSurrogate(r) {
			i++
			if i == len(u) {
				return nil, ErrInvalid
			}
			r = utf16.DecodeRune(r, rune(u[i]))
		}
		if r == utf8.RuneError {
			return nil, ErrInvalid
		}
		out = utf8.AppendRune(out, r)
	}
	return out, nil
}

func (cp systemPage) encodeUnits(u []uint16) ([]byte, error) {
	if len(u) == 0 {
		return nil, nil
	}
	n, _, _ := fromWide.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), 0, 0, 0, 0)
	if n == 0 || n > 64<<20 {
		return nil, ErrInvalid
	}
	dst := make([]byte, n)
	w, _, _ := fromWide.Call(uintptr(cp), 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&dst[0])), n, 0, 0)
	if w != n {
		return nil, ErrInvalid
	}
	return dst, nil
}

func toUTF16(src []byte) ([]uint16, error) {
	if !utf8.Valid(src) || len(src) > 32<<20 {
		return nil, ErrInvalid
	}
	u := make([]uint16, 0, utf8.RuneCount(src))
	for b := src; len(b) > 0; {
		r, n := utf8.DecodeRune(b)
		u = utf16.AppendRune(u, r)
		b = b[n:]
	}
	return u, nil
}

func (cp systemPage) encode(src []byte) ([]byte, error) {
	u, err := toUTF16(src)
	if err != nil {
		return nil, err
	}
	raw, err := cp.encodeUnits(u)
	if err != nil {
		return nil, err
	}
	// Even apparently successful best-fit conversions can replace a
	// character with a lookalike or '?'. Reject such substitutions.
	check, err := cp.decode(raw)
	if err != nil || !bytes.Equal(check, src) {
		return nil, ErrInvalid
	}
	return raw, nil
}

func platformCatalog() []section {
	var list []section
	group := func(title string) { list = append(list, section{title: title}) }
	add := func(id int, name, aliases string) {
		ok, _, _ := isCodePage.Call(uintptr(id))
		if ok == 0 {
			return
		}
		cp := systemPage(id)
		codec := recordCodec{cp.decode, cp.encode}
		tag := "cp" + strconv.Itoa(id)
		if name == "" {
			name = "CP" + strconv.Itoa(id)
		}
		g := &list[len(list)-1]
		g.entries = append(g.entries, entry{name, codec, strings.Join([]string{tag, "x" + tag, "windows" + strconv.Itoa(id), aliases}, " ")})
	}
	group("DOS 与早期标准")
	for _, n := range []int{708, 720, 737, 775, 857, 861, 864, 869} {
		add(n, "", "ibm"+strconv.Itoa(n))
	}
	add(20105, "IA5", "xia5")
	add(20106, "IA5 German", "xia5german")
	add(20107, "IA5 Swedish", "xia5swedish")
	add(20108, "IA5 Norwegian", "xia5norwegian")
	add(20261, "T.61", "t61")
	add(20269, "ISO 6937", "iso69372")
	group("东亚旧代码页")
	add(1361, "Johab", "ms1361")
	add(20000, "CNS CP20000", "xchinesecns")
	add(20001, "TCA CP20001", "")
	add(20002, "Eten CP20002", "xchineseeten")
	add(20003, "IBM 5550", "")
	add(20004, "TeleText CP20004", "")
	add(20005, "Wang CP20005", "")
	add(20932, "JIS CP20932", "")
	add(20936, "GB2312 CP20936", "")
	add(20949, "Wansung CP20949", "")
	add(50221, "JIS CP50221", "")
	add(50222, "JIS CP50222", "")
	add(50229, "ISO-2022 繁中", "")
	add(51949, "EUC-KR CP51949", "")
	group("Mac 地区编码")
	for _, page := range []struct {
		id          int
		name, alias string
	}{
		{10001, "Japanese", "japanese"}, {10002, "繁中", "chinesetrad"}, {10003, "Korean", "korean"},
		{10004, "Arabic", "arabic"}, {10005, "Hebrew", "hebrew"}, {10006, "Greek", "greek"},
		{10008, "简中", "chinesesimp"}, {10010, "Romanian", "romanian"}, {10017, "Ukrainian", "ukrainian"},
		{10021, "Thai", "thai"}, {10029, "Central Europe", "ce"}, {10079, "Icelandic", "icelandic"},
		{10081, "Turkish", "turkish"}, {10082, "Croatian", "croatian"},
	} {
		add(page.id, "Mac "+page.name, "xmac"+page.alias+" mac"+page.alias)
	}
	group("印度文字 ISCII")
	for i, name := range strings.Fields("DE BE TA TE AS OR KA MA GU PA") {
		add(57002+i, "ISCII "+name, "xiscii"+name)
	}
	group("EBCDIC 与欧元变体")
	for _, id := range []int{500, 870, 875, 1026, 1141, 1142, 1143, 1144, 1145, 1146, 1147, 1148, 1149} {
		add(id, "", fmt.Sprintf("ibm%d ibm%05d", id, id))
	}
	group("EBCDIC 地区编码")
	for i, n := range []int{273, 277, 278, 280, 284, 285, 290, 297, 420, 423, 424, 833, 838, 871, 880, 905, 924, 1025} {
		if i == 9 {
			group("EBCDIC 地区编码 II")
		}
		add(20000+n, "IBM "+strconv.Itoa(n), "cp"+strconv.Itoa(n))
	}
	return append(list, icuCatalog()...)
}
