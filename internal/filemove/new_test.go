//go:build !windows

package filemove

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExclusive(t *testing.T) {
	for name, move := range map[string]func(string, string) error{"native": New, "fallback": linkMove} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			a, b := filepath.Join(dir, "音轨 A"), filepath.Join(dir, "音轨 B")
			if err := os.WriteFile(a, []byte("source"), 0640); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(b, []byte("existing"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := move(a, b); !errors.Is(err, os.ErrExist) {
				t.Fatalf("existing target: %v", err)
			}
			if v, err := os.ReadFile(b); err != nil || string(v) != "existing" {
				t.Fatal("target was replaced", err)
			}
			if err := os.Remove(b); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("missing", b); err != nil {
				t.Fatal(err)
			}
			if err := move(a, b); !errors.Is(err, os.ErrExist) {
				t.Fatalf("dangling symlink: %v", err)
			}
			if err := os.Remove(b); err != nil {
				t.Fatal(err)
			}
			if err := move(a, b); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(a); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("source remains", err)
			}
			if v, err := os.ReadFile(b); err != nil || string(v) != "source" {
				t.Fatal("wrong target", err)
			}
		})
	}
}
