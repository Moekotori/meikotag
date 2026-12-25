package filemove

import "golang.org/x/sys/unix"

func renameExclusive(from, to string) (err error, supported bool) {
	err = unix.RenamexNp(from, to, unix.RENAME_EXCL)
	return err, err != unix.ENOSYS && err != unix.EINVAL && err != unix.EOPNOTSUPP && err != unix.ENOTSUP
}
