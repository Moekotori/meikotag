//go:build linux || darwin || freebsd

package media

import (
	"encoding/binary"
	"os"
	"syscall"
)

func fileKey(f *os.File) string {
	fi, e := f.Stat()
	if e != nil {
		return ""
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Ino == 0 || st.Nlink > 1 {
		return ""
	}
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:], uint64(st.Dev))
	binary.LittleEndian.PutUint64(b[8:], uint64(st.Ino))
	return string(b[:])
}
