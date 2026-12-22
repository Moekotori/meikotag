//go:build !linux && !darwin && !freebsd && !windows

package media

import "os"

func fileKey(*os.File) string { return "" }
