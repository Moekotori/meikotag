package organize

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/ebitengine/purego"
)

// Load versioned ICU symbols only for Han rules. A missing library must
// never prevent the editor from starting on another distribution.
type hanICU struct {
	open      func(*uint16, int32, int32, uintptr, int32, uintptr, *int32) uintptr
	transform func(uintptr, *uint16, *int32, int32, int32, *int32, *int32)
	close     func(uintptr)
}

var systemHan = sync.OnceValue(func() *hanICU {
	for _, dir := range []string{"/usr/lib/x86_64-linux-gnu", "/usr/lib/aarch64-linux-gnu", "/usr/lib64", "/usr/lib"} {
		files, _ := filepath.Glob(filepath.Join(dir, "libicui18n.so.*"))
		for i := len(files) - 1; i >= 0; i-- {
			version := strings.TrimPrefix(filepath.Ext(files[i]), ".")
			if _, err := strconv.Atoi(version); err != nil || !strings.HasSuffix(files[i], ".so."+version) {
				continue
			}
			handle, err := purego.Dlopen(files[i], purego.RTLD_NOW|purego.RTLD_LOCAL)
			if err != nil {
				continue
			}
			open, e1 := purego.Dlsym(handle, "utrans_openU_"+version)
			transform, e2 := purego.Dlsym(handle, "utrans_transUChars_"+version)
			closeFn, e3 := purego.Dlsym(handle, "utrans_close_"+version)
			if e1 != nil || e2 != nil || e3 != nil {
				purego.Dlclose(handle)
				continue
			}
			icu := new(hanICU)
			purego.RegisterFunc(&icu.open, open)
			purego.RegisterFunc(&icu.transform, transform)
			purego.RegisterFunc(&icu.close, closeFn)
			return icu
		}
	}
	return nil
})

func convertHan(s string, traditional bool) (string, error) {
	if s == "" {
		return "", nil
	}
	icu := systemHan()
	if icu == nil {
		return "", errors.New("繁简转换需要系统 ICU（libicui18n）")
	}
	name := "Traditional-Simplified"
	if traditional {
		name = "Simplified-Traditional"
	}
	id := utf16.Encode([]rune(name))
	var status int32
	tr := icu.open(&id[0], int32(len(id)), 0, 0, 0, 0, &status)
	if status > 0 || tr == 0 {
		return "", errors.New("系统 ICU 缺少繁简转换数据")
	}
	defer icu.close(tr)
	text := utf16.Encode([]rune(s))
	n := int32(len(text))
	limit := n
	status = 0
	text = append(text, make([]uint16, len(text)+8)...)
	icu.transform(tr, &text[0], &n, int32(len(text)), 0, &limit, &status)
	if status > 0 || n < 0 || n > int32(len(text)) {
		return "", errors.New("繁简转换失败或结果过长")
	}
	return string(utf16.Decode(text[:n])), nil
}
