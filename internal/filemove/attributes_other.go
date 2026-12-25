//go:build !darwin && !linux

package filemove

import "os"

func CopyAttributes(*os.File, *os.File) error                { return nil }
func CopyPathAttributes(string, os.FileInfo, *os.File) error { return nil }
