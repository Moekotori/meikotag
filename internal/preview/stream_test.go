package preview

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecoderFailureMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.mp3")
	if err := os.WriteFile(path, []byte("not an audio file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := executable(); err != nil {
		t.Skip("requires local FFmpeg")
	}
	d, err := Open(t.Context(), path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = d.Read(make([]float32, 128))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || strings.Contains(err.Error(), "exit status") || !strings.Contains(err.Error(), "文件是否完整") {
		t.Fatalf("decoder error = %v", err)
	}
}
