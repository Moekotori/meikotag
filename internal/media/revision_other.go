//go:build !windows

package media

import "os"

func keyAndToken(f *os.File) (string, string) { return fileKey(f), "" }

func fileToken(string) string { return "" }

func (Record) DiffersOnlyByCreationTime(string) bool { return false }
