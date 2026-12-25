package filemove

import (
	"os"
	"syscall"
)

func sameChangeTime(a, b os.FileInfo) bool {
	x, ok := a.Sys().(*syscall.Stat_t)
	y, valid := b.Sys().(*syscall.Stat_t)
	return ok && valid && x.Ctimespec == y.Ctimespec
}
