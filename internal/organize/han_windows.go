package organize

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var mapHan = windows.NewLazySystemDLL("kernel32.dll").NewProc("LCMapStringEx")

func convertHan(s string, traditional bool) (string, error) {
	if s == "" {
		return "", nil
	}
	flags := uintptr(0x02000000) // LCMAP_SIMPLIFIED_CHINESE
	if traditional {
		flags = 0x04000000
	}
	locale, _ := windows.UTF16PtrFromString("zh-CN")
	src, err := windows.UTF16FromString(s)
	if err != nil {
		return "", err
	}
	call := func(dst *uint16, n int) (uintptr, error) {
		r, _, e := mapHan.Call(uintptr(unsafe.Pointer(locale)), flags, uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)-1), uintptr(unsafe.Pointer(dst)), uintptr(n), 0, 0, 0)
		if r == 0 {
			return 0, e
		}
		return r, nil
	}
	size, err := call(nil, 0)
	if err != nil {
		return "", err
	}
	out := make([]uint16, size)
	n, err := call(&out[0], len(out))
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(out[:n]), nil
}
