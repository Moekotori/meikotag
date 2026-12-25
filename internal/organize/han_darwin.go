package organize

import (
	"errors"
	"sync"
	"unicode/utf16"

	"github.com/ebitengine/purego"
)

// Core Foundation uses signed pointer-sized indexes. MeikoTag targets the
// 64-bit Intel and Apple silicon ABIs. Keep all CF objects local to a rule.
type cfRange struct{ Location, Length int64 }
type hanCF struct {
	mutable    func(uintptr, int64) uintptr
	appendText func(uintptr, *uint16, int64)
	transform  func(uintptr, uintptr, uintptr, uint8) uint8
	length     func(uintptr) int64
	characters func(uintptr, cfRange, *uint16)
	release    func(uintptr)
}

// Match MyGo's system framework loading. The app can still edit tags if a
// translation service is unavailable, without a build-time framework SDK.
var systemHan = sync.OnceValue(func() *hanCF {
	handle, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	cf := new(hanCF)
	for name, fn := range map[string]any{
		"CFStringCreateMutable":    &cf.mutable,
		"CFStringAppendCharacters": &cf.appendText,
		"CFStringTransform":        &cf.transform,
		"CFStringGetLength":        &cf.length,
		"CFStringGetCharacters":    &cf.characters,
		"CFRelease":                &cf.release,
	} {
		address, err := purego.Dlsym(handle, name)
		if err != nil {
			purego.Dlclose(handle)
			return nil
		}
		purego.RegisterFunc(fn, address)
	}
	return cf
})

func (cf *hanCF) text(s string) uintptr {
	v := cf.mutable(0, 0)
	if v != 0 && s != "" {
		data := utf16.Encode([]rune(s))
		cf.appendText(v, &data[0], int64(len(data)))
	}
	return v
}

func convertHan(s string, traditional bool) (string, error) {
	if s == "" {
		return "", nil
	}
	cf := systemHan()
	if cf == nil {
		return "", errors.New("系统繁简转换服务不可用")
	}
	name := "Traditional-Simplified"
	if traditional {
		name = "Simplified-Traditional"
	}
	value := cf.text(s)
	if value == 0 {
		return "", errors.New("无法准备繁简转换")
	}
	defer cf.release(value)
	id := cf.text(name)
	if id == 0 {
		return "", errors.New("无法选择繁简转换规则")
	}
	defer cf.release(id)
	if cf.transform(value, 0, id, 0) == 0 {
		return "", errors.New("系统繁简转换失败")
	}
	n := cf.length(value)
	if n <= 0 || n > ruleTextLimit {
		return "", errors.New("繁简转换结果为空或过长")
	}
	out := make([]uint16, n)
	cf.characters(value, cfRange{Length: n}, &out[0])
	return string(utf16.Decode(out)), nil
}
