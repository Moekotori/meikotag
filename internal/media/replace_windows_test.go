package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestBriefFileLock(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "song.wav"), filepath.Join(dir, "edited.wav")
	for _, test := range []string{"success", "changed", "source", "cancel", "permanent"} {
		t.Run(test, func(t *testing.T) {
			if err := os.WriteFile(a, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(b, []byte("edited"), 0600); err != nil {
				t.Fatal(err)
			}
			r := Receipt{Path: a}
			var err error
			if r.Before, err = FileStamp(a); err != nil {
				t.Fatal(err)
			}
			if r.After, err = FileStamp(b); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tries := 0
			err = renameVerified(ctx, b, r.Path, r.After, r.Before, func(old, new string) error {
				tries++
				if test == "permanent" {
					return windows.ERROR_ACCESS_DENIED
				}
				if tries > 1 {
					return os.Rename(old, new)
				}
				switch test {
				case "source", "changed":
					v := a
					if test == "source" {
						v = b
					}
					if err := os.WriteFile(v, []byte("external change"), 0600); err != nil {
						t.Fatal(err)
					}
				case "cancel":
					cancel()
				}
				return &os.LinkError{Op: "rename", Old: old, New: new, Err: windows.ERROR_SHARING_VIOLATION}
			})
			want, expected := 1, ErrChanged
			switch test {
			case "success":
				want, expected = 2, nil
			case "cancel":
				expected = context.Canceled
			case "permanent":
				want, expected = 4, windows.ERROR_ACCESS_DENIED
			}
			if tries != want || !errors.Is(err, expected) {
				t.Fatal(tries, err)
			}
			v, err := os.ReadFile(a)
			if err != nil || (string(v) == "edited") != (test == "success") {
				t.Fatal(err, string(v))
			}
		})
	}
}
