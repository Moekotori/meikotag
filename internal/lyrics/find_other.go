//go:build !windows

package lyrics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

func FindSidecars(ctx context.Context, path string) []string {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	var files []string
	for _, ext := range sidecarExtensions {
		if ctx.Err() != nil {
			return nil
		}
		p := stem + "." + ext
		if fi, e := os.Lstat(p); e == nil && fi.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	return files
}
