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
	prefix := strings.ToLower(filepath.Base(stem)) + "."
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil
	}
	defer dir.Close()
	found := map[string]string{}
	for ctx.Err() == nil {
		entries, e := dir.ReadDir(128)
		for _, entry := range entries {
			if suffix, ok := strings.CutPrefix(strings.ToLower(entry.Name()), prefix); ok && entry.Type().IsRegular() {
				found[suffix] = entry.Name()
			}
		}
		if e != nil {
			return sidecarMatches(path, found)
		}
	}
	return nil
}
