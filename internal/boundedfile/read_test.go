package boundedfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoundedRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	for _, text := range []string{"", "abcd", "abcde"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Read(t.Context(), path, 4)
		if len(text) > 4 {
			if got != nil || !errors.Is(err, ErrTooLarge) {
				t.Fatal(got, err)
			}
		} else if err != nil || string(got) != text || cap(got) != len(text) {
			t.Fatal(got, err)
		}
	}
	for _, text := range []string{"abcd", "ab", ""} {
		if got, err := readExact(strings.NewReader(text), 3); err == nil || got != nil {
			t.Fatal("accepted length change", text)
		}
	}
	if _, err := Read(t.Context(), filepath.Dir(path), 1024); err == nil {
		t.Fatal("accepted directory")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, path, 4); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
