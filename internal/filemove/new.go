//go:build !windows

// Package filemove publishes a completed regular file without overwriting
// another writer's destination. Both paths must be on the same filesystem.
package filemove

import "os"

func New(from, to string) error {
	if err, supported := renameExclusive(from, to); supported {
		if err != nil {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
		}
		return nil
	}
	return linkMove(from, to)
}

// Older kernels and some network volumes lack exclusive rename. Never
// substitute a check followed by an overwriting rename.
func linkMove(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &os.LinkError{Op: "link", Old: from, New: to, Err: os.ErrInvalid}
	}
	if err := os.Link(from, to); err != nil {
		return err
	}
	if err := os.Remove(from); err != nil {
		if current, e := os.Lstat(to); e == nil && os.SameFile(info, current) {
			_ = os.Remove(to)
		}
		return err
	}
	return nil
}
