package charset

import (
	"bytes"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Modern Windows exposes an optional, version-independent ICU API. Load
// the system DLL only when listing or using non-built-in character sets.
// Every conversion owns a fresh UConverter and both stop-on-error callbacks.
var (
	icuDLL       = windows.NewLazySystemDLL("icu.dll")
	icuOpen      = icuDLL.NewProc("ucnv_open")
	icuClose     = icuDLL.NewProc("ucnv_close")
	icuDecode    = icuDLL.NewProc("ucnv_toUChars")
	icuEncode    = icuDLL.NewProc("ucnv_fromUChars")
	icuSetRead   = icuDLL.NewProc("ucnv_setToUCallBack")
	icuSetWrite  = icuDLL.NewProc("ucnv_setFromUCallBack")
	icuStopRead  = icuDLL.NewProc("UCNV_TO_U_CALLBACK_STOP")
	icuStopWrite = icuDLL.NewProc("UCNV_FROM_U_CALLBACK_STOP")
)

type icuPage string

func (page icuPage) open() uintptr {
	name, e := windows.BytePtrFromString(string(page))
	if e != nil {
		return 0
	}
	var status int32
	handle, _, _ := icuOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&status)))
	if handle == 0 {
		return 0
	}
	if status <= 0 {
		status = 0
		icuSetRead.Call(handle, icuStopRead.Addr(), 0, 0, 0, uintptr(unsafe.Pointer(&status)))
		icuSetWrite.Call(handle, icuStopWrite.Addr(), 0, 0, 0, uintptr(unsafe.Pointer(&status)))
		if status <= 0 {
			return handle
		}
	}
	icuClose.Call(handle)
	return 0
}

// ICU reports lengths in source and destination units (bytes vs UChars).
// Preflight with a zero-capacity buffer before allocating bounded output.
func convertICU[D, S byte | uint16](page icuPage, proc *windows.LazyProc, source []S) ([]D, error) {
	if len(source) == 0 {
		return nil, nil
	}
	handle := page.open()
	if handle == 0 {
		return nil, ErrUnknown
	}
	defer icuClose.Call(handle)
	var status int32
	n, _, _ := proc.Call(handle, 0, 0, uintptr(unsafe.Pointer(&source[0])), uintptr(len(source)), uintptr(unsafe.Pointer(&status)))
	const overflow = 15 // U_BUFFER_OVERFLOW_ERROR
	if n == 0 || status > 0 && status != overflow {
		return nil, ErrInvalid
	}
	var unit D
	if n > (64<<20)/unsafe.Sizeof(unit) {
		return nil, ErrTooLarge
	}
	dest := make([]D, n)
	status = 0
	got, _, _ := proc.Call(handle, uintptr(unsafe.Pointer(&dest[0])), n, uintptr(unsafe.Pointer(&source[0])), uintptr(len(source)), uintptr(unsafe.Pointer(&status)))
	if status > 0 || got != n {
		return nil, ErrInvalid
	}
	return dest, nil
}

func (page icuPage) decode(src []byte) ([]byte, error) {
	u, e := convertICU[uint16](page, icuDecode, src)
	if e != nil {
		return nil, e
	}
	return fromUTF16(u)
}

func (page icuPage) encode(src []byte) ([]byte, error) {
	u, e := toUTF16(src)
	if e != nil {
		return nil, e
	}
	raw, e := convertICU[byte](page, icuEncode, u)
	if e != nil {
		return nil, e
	}
	// Some converters discard default-ignorable characters even with
	// STOP callbacks. Require exact recovery before returning the bytes.
	check, e := page.decode(raw)
	if e != nil || !bytes.Equal(check, src) {
		return nil, ErrInvalid
	}
	return raw, nil
}

func icuCatalog() []section {
	for _, p := range []*windows.LazyProc{icuOpen, icuClose, icuDecode, icuEncode, icuSetRead, icuSetWrite, icuStopRead, icuStopWrite} {
		if p.Find() != nil {
			return nil
		}
	}
	var list []section
	group := func(title string) { list = append(list, section{title: title}) }
	add := func(display, converter, aliases string) {
		if converter == "" {
			converter = display
		}
		page := icuPage(converter)
		handle := page.open()
		if handle == 0 {
			return
		}
		icuClose.Call(handle)
		g := &list[len(list)-1]
		g.entries = append(g.entries, entry{display, recordCodec{page.decode, page.encode}, aliases})
	}
	ibm := func(ids ...int) {
		for _, id := range ids {
			num := strconv.Itoa(id)
			aliases := "cp" + num
			if id == 1125 {
				aliases += " cp866u"
			}
			add("IBM "+num, "ibm-"+num, aliases)
		}
	}
	group("压缩 Unicode 与通信编码")
	add("SCSU", "", "")
	add("BOCU-1", "", "csbocu1")
	add("GSM 03.38", "gsm-03.38-2009", "gsm0338 gsm7")
	add("LMBCS-1", "", "lmbcs")
	add("X11 Compound Text", "x11-compound-text", "compoundtext")
	group("东亚扩展")
	add("EUC-TW", "euc-tw-2014", "cns11643 xeuctw")
	add("HKSCS 2008", "ibm-1375_P100-2008", "big5hkscs2008 cp1375 ibm1375")
	add("MS950 HKSCS", "ibm-5471_P100-2006", "xms950hkscs hkbig5 cp5471 ibm5471")
	add("ISO-2022-JP-1", "ISO_2022,locale=ja,version=1", "")
	add("ISO-2022-JP-2", "ISO_2022,locale=ja,version=2", "csiso2022jp2")
	add("ISO-2022-CN-EXT", "ISO_2022,locale=zh,version=1", "")
	add("ISO-2022-CN-CNS", "ISO_2022,locale=zh,version=2", "")
	ibm(942, 943, 954, 964, 970, 1363, 1373, 1383, 1386, 33722)
	group("DOS 与地区扩展")
	ibm(851, 856, 867, 868, 901, 902, 922, 1006, 1051, 1098, 1124, 1125, 1129, 1131, 1133, 1162, 1276)
	group("EBCDIC 双字节与地区扩展")
	ibm(803, 918, 930, 933, 935, 937, 939, 1097, 1112, 1122, 1123, 1130, 1132, 1137, 1364, 1371, 1388, 1390, 1399)
	group("EBCDIC 其他变体")
	ibm(1153, 1154, 1155, 1156, 1157, 1158, 1160, 1164, 4899, 4971, 12712, 16804)
	add("EBCDIC XML US", "ebcdic-xml-us", "")
	return list
}
