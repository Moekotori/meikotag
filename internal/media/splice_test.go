package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamingSplices(t *testing.T) {
	dir := t.TempDir()
	input := bytes.Repeat([]byte("0123456789ABCDE"), 76001)
	path := filepath.Join(dir, "source")
	if err := os.WriteFile(path, input, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	out := filepath.Join(dir, "out")
	run := func(ctx context.Context, size int64, parts ...splice) error {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		err = copySections(ctx, f, src, size, parts)
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		return err
	}
	n := int64(len(input))
	big := bytes.Repeat([]byte("artwork"), 180000)
	const boundary = 512 << 10
	edits := []splice{{0, 0, []byte("tag")}, {13, 21, nil}, {21, 21, []byte("data")}, {boundary, boundary + 7, big}, {n, n, []byte("tail")}}
	if err = run(t.Context(), n, edits...); err != nil {
		t.Fatal(err)
	}
	want := bytes.Join([][]byte{[]byte("tag"), input[:13], []byte("data"), input[21:boundary], big, input[boundary+7:], []byte("tail")}, nil)
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, want) {
		t.Fatal("splice changed retained data", len(got), len(want), err)
	}
	if err = run(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, input) {
		t.Fatal("unmodified backup mismatch", err)
	}
	if err = run(t.Context(), n, splice{0, 12, nil}, splice{11, 20, nil}); !errors.Is(err, errLayout) {
		t.Fatal(err)
	}
	if err = run(t.Context(), n+1); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = run(ctx, n, edits...); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
