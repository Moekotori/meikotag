//go:build !windows

package update

import "os"

// Only used by portable swap tests. Install requires Windows.
func moveNew(src, dst string) error { return os.Link(src, dst) }

func fileVersion(path string) string { return "" }
