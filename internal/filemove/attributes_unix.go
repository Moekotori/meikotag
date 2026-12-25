//go:build linux || darwin

package filemove

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

// CopyAttributes keeps file-manager metadata on a newly written sibling.
// Only copy user metadata, never system capabilities or code signatures.
// Filesystems without extended attributes need no additional work.
func CopyAttributes(src, dst *os.File) error {
	defer runtime.KeepAlive(src)
	defer runtime.KeepAlive(dst)
	fd := int(src.Fd())
	var names [256]byte
	list := names[:]
	n, err := unix.Flistxattr(fd, list)
	if err == unix.ENOTSUP || err == unix.EOPNOTSUPP || err == unix.ENOSYS {
		return nil
	}
	if err == unix.ERANGE {
		list = make([]byte, 64<<10)
		n, err = unix.Flistxattr(fd, list)
	}
	if err != nil {
		return fmt.Errorf("无法读取文件扩展属性 · %w", err)
	}
	list = list[:n]
	var scratch []byte
	budget := 4 << 20
	for len(list) > 0 {
		i := bytes.IndexByte(list, 0)
		if i <= 0 {
			return errors.New("文件扩展属性名称无效")
		}
		key := string(list[:i])
		list = list[i+1:]
		if !keepAttribute(key) {
			continue
		}
		size, err := unix.Fgetxattr(fd, key, nil)
		if err != nil {
			return fmt.Errorf("无法读取文件扩展属性 · %w", err)
		}
		if size > budget {
			return errors.New("文件扩展属性超过 4 MiB，已取消替换")
		}
		budget -= size
		if size > cap(scratch) {
			scratch = make([]byte, size)
		}
		value := scratch[:size]
		actual, err := unix.Fgetxattr(fd, key, value)
		if err != nil || actual != size {
			return errors.New("读取时文件扩展属性发生变化，已取消替换")
		}
		if err := unix.Fsetxattr(int(dst.Fd()), key, value, 0); err != nil {
			return fmt.Errorf("无法保留文件扩展属性 · %w", err)
		}
	}
	return nil
}

func keepAttribute(name string) bool {
	if runtime.GOOS == "linux" {
		return strings.HasPrefix(name, "user.") || name == "system.posix_acl_access"
	}
	return strings.HasPrefix(name, "com.apple.metadata:") || name == "com.apple.FinderInfo" ||
		name == "com.apple.ResourceFork" || name == "com.apple.quarantine"
}

// CopyPathAttributes is for exports and companions that don't already hold
// the original file open. Never follow an unverified path after the dialog.
func CopyPathAttributes(path string, before os.FileInfo, dst *os.File) error {
	if before == nil {
		return nil
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	src := os.NewFile(uintptr(fd), path)
	defer src.Close()
	fi, err := src.Stat()
	if err != nil || !Unchanged(before, fi) {
		return errors.New("导出目标已变化，已取消替换")
	}
	return CopyAttributes(src, dst)
}
