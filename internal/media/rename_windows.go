package media

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
	"meikotag/internal/filemove"
)

// MoveFileEx cannot replace an open destination even when every reader
// shares deletion. Only then try a single atomic replacement. Unsupported
// volumes and non-sharing readers retain the normal guarded retry path.
func renameMedia(from, to string) error {
	err := os.Rename(from, to)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return err
	}
	if replaceOpenMedia(from, to) == nil {
		return nil
	}
	return err
}

// Open both regular files without write sharing. Do not follow reparse points,
// ignore read-only attributes, or allow another writer to be displaced.
func mediaHandle(path string, access uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil ||
		info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_READONLY) != 0 {
		windows.CloseHandle(h)
		return 0, windows.ERROR_ACCESS_DENIED
	}
	return h, nil
}

func mediaWinPath(path string) (string, error) { return filemove.WindowsPath(path) }

func replaceOpenMedia(from, to string) error {
	from, err := mediaWinPath(from)
	if err != nil {
		return err
	}
	path, err := mediaWinPath(to)
	if err != nil {
		return err
	}
	name, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	dst, err := mediaHandle(path, windows.GENERIC_READ)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(dst)
	src, err := mediaHandle(from, windows.GENERIC_READ|windows.DELETE)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(src)

	// FILE_RENAME_INFO has a pointer-sized RootDirectory and a variable-length
	// UTF-16 name. FileNameLength excludes the trailing null.
	type renameInfo struct {
		flags  uint32
		root   windows.Handle
		length uint32
		name   [1]uint16
	}
	buf := make([]byte, int(unsafe.Sizeof(renameInfo{}))+2*len(name))
	info := (*renameInfo)(unsafe.Pointer(&buf[0]))
	info.flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.length = uint32(2 * (len(name) - 1))
	copy(unsafe.Slice(&info.name[0], len(name)), name)
	return windows.SetFileInformationByHandle(src, windows.FileRenameInfoEx, &buf[0], uint32(len(buf)))
}

// Deny in-place writers while permitting the final rename and read-back.
func pinStaged(path string) (*os.File, error) {
	p, e := mediaWinPath(path)
	if e != nil {
		return nil, e
	}
	h, e := mediaHandle(p, windows.GENERIC_READ)
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(h), path), nil
}

func publishNew(from, to string) error { return filemove.New(from, to) }
