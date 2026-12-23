//go:build !windows

package media

import "os"

func renameMedia(from, to string) error { return os.Rename(from, to) }
