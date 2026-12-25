//go:build !windows

package library

import "meikotag/internal/filemove"

// The journal must be able to identify a single owner after a crash.
func archiveRename(from, to string) error { return filemove.Atomic(from, to) }
