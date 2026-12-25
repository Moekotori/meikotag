package filemove

import "os"

// Unchanged checks identity, contents metadata and permissions. On Linux
// and macOS, restoring mtime cannot hide a change to a staged file.
func Unchanged(before, after os.FileInfo) bool {
	return before != nil && after != nil && before.Mode().IsRegular() && before.Mode() == after.Mode() &&
		before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) &&
		os.SameFile(before, after) && sameChangeTime(before, after)
}
