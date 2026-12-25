//go:build !linux && !darwin

package filemove

import "os"

// Windows uses a token obtained from the pinned handle.
func sameChangeTime(os.FileInfo, os.FileInfo) bool { return true }
