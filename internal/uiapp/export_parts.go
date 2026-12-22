package uiapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Write each page once. Only a complete single page replaces the path
// selected in the save dialog. Multiple pages stay in a unique sibling
// folder. On error remove only the files this call created.
func writeParts(ctx context.Context, path, ext string, produce func(func([]byte) error) error) (string, int, error) {
	base := filepath.Base(path)
	if !strings.HasSuffix(strings.ToLower(base), ext) {
		return "", 0, errors.New("请保留 " + ext + " 扩展名")
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), base[:len(base)-len(ext)]+"-分卷-*")
	if err != nil {
		return "", 0, err
	}
	part := func(n int) string { return filepath.Join(dir, fmt.Sprintf("%04d%s", n, ext)) }
	n := 0
	keep := false
	defer func() {
		if !keep {
			for i := 1; i <= n; i++ {
				_ = os.Remove(part(i))
			}
			_ = os.Remove(dir)
		}
	}()
	err = produce(func(b []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, e := os.OpenFile(part(n+1), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		n++
		_, e = f.Write(b)
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e != nil {
			return e
		}
		return ce
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", 0, err
	}
	if n == 0 {
		return "", 0, errors.New("没有可导出的内容")
	}
	if n == 1 {
		if err = os.Rename(part(1), path); err != nil {
			return "", 0, err
		}
		return path, 1, nil
	}
	keep = true
	return dir, n, nil
}
