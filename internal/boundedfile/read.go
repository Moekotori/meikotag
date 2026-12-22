// Package boundedfile reads size-limited, regular, local side files.
// Audio streams and remote responses use their own streaming paths.
package boundedfile

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
)

var ErrTooLarge = errors.New("文件过大")

// Read allocates a single payload buffer after checking the open handle.
// The extra byte detects a concurrent append without unbounded growth.
func Read(ctx context.Context, path string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() < 0 {
		return nil, errors.New("请选择普通文件")
	}
	if info.Size() > limit || info.Size() >= math.MaxInt {
		return nil, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return readExact(f, int(info.Size()))
}

func readExact(r io.Reader, size int) ([]byte, error) {
	data := make([]byte, size+1)
	n, err := io.ReadFull(r, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if n != size {
		return nil, errors.New("读取时文件大小发生变化，请重试")
	}
	return data[:n:n], nil
}
