//go:build !windows

package library

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockArchiveFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
