package library

import "golang.org/x/sys/windows"

// MoveFile fails if another file appeared after preview. os.Rename would replace it.
func moveNew(from, to string) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(a, b)
}
