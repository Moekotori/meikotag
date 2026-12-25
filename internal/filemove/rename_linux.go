package filemove

import "golang.org/x/sys/unix"

func renameExclusive(from, to string) (err error, supported bool) {
	err = unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	return err, err != unix.ENOSYS && err != unix.EINVAL && err != unix.EOPNOTSUPP
}
