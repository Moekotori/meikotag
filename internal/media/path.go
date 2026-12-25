package media

import (
	"runtime"
	"strings"
)

// SamePath compares stored path components, without opening the file.
// Unix indexes keep distinct spellings. Resolve actual aliases by identity.
func SamePath(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}
