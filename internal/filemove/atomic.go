//go:build !windows

package filemove

import "os"

// Atomic requires an exclusive rename in a single filesystem operation.
// Unlike New, it cannot fall back to link and unlink: a recovery journal
// cannot distinguish an interrupted link from an unrelated new occupant.
func Atomic(from, to string) error {
	err, supported := renameExclusive(from, to)
	if !supported && err == nil {
		err = os.ErrInvalid
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
