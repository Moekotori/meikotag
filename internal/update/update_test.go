package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStableRelease(t *testing.T) {
	data := `{"tag_name":"v0.10.0","assets":[{"name":"` + assetName + `","size":32,"digest":"sha256:%064x"}]}`
	raw := fmt.Sprintf(data, 1)
	r, err := parseRelease(strings.NewReader(raw), "0.9.9")
	if err != nil || r == nil || r.Version != "0.10.0" || r.digest[31] != 1 || r.Page() != Releases+"/tag/v0.10.0" {
		t.Fatalf("release: %+v %v", r, err)
	}
	for _, input := range []string{raw, strings.Replace(raw, "v0.10.0", "v0.9.9", 1), `{"tag_name":"v2.0.0","draft":true}`, `{"tag_name":"v2.0.0","prerelease":true}`} {
		if r, err := parseRelease(strings.NewReader(input), "0.10.0"); err != nil || r != nil {
			t.Fatal(input, r, err)
		}
	}
	for _, input := range []string{strings.Replace(raw, "sha256:", "", 1), strings.Replace(raw, assetName, "other.zip", 1), strings.Replace(raw, "v0.10.0", "../test", 1)} {
		if _, err := parseRelease(strings.NewReader(input), "0.1.0"); err == nil {
			t.Fatal(input)
		}
	}
}

func TestUpdateGuard(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, executable)
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	prev, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"other.txt", executable} {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, "invalid"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := Release{size: int64(buf.Len()), digest: sha256.Sum256(buf.Bytes())}
	run := func(ctx context.Context, b []byte) {
		t.Helper()
		if err := r.install(ctx, path, prev, bytes.NewReader(b), nil); err == nil {
			t.Fatal("accepted invalid package")
		}
		if files, _ := os.ReadDir(dir); len(files) != 1 {
			t.Fatal(files)
		}
	}
	run(t.Context(), buf.Bytes())
	run(t.Context(), buf.Bytes()[1:])
	run(t.Context(), append(buf.Bytes(), 1))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	run(ctx, buf.Bytes())
	r.digest[0] ^= 1
	run(t.Context(), buf.Bytes())
	if err := replace(path, prev, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected rollback")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
		t.Fatal(string(b), err)
	}
}

// Exercise the real Windows portable archive only on request. All swaps
// happen inside a private directory and no downloaded code is started.
func TestPortableUpdate(t *testing.T) {
	path := os.Getenv("MEIKOTAG_UPDATE_ZIP")
	if path == "" {
		t.Skip("set MEIKOTAG_UPDATE_ZIP to a locally built ZIP")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		t.Fatal(err)
	}
	r := Release{size: n, digest: [32]byte(h.Sum(nil))}
	dir := t.TempDir()
	dst := filepath.Join(dir, executable)
	if err := os.WriteFile(dst, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if version := os.Getenv("MEIKOTAG_UPDATE_VERSION"); version != "" {
		r.Version = "99999.0.0"
		if err := r.install(t.Context(), dst, before, io.NewSectionReader(f, 0, n), nil); err == nil || !strings.Contains(err.Error(), "版本") {
			t.Fatal("mismatched version passed", err)
		}
		if old, err := os.ReadFile(dst); err != nil || string(old) != "previous" {
			t.Fatal("mismatched version touched original", err)
		}
		r.Version = version
	}
	if err := r.install(t.Context(), dst, before, io.NewSectionReader(f, 0, n), nil); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(dst + ".previous")
	files, _ := os.ReadDir(dir)
	if err != nil || string(old) != "previous" || len(files) != 2 || !appBinary(dst) {
		t.Fatal(err, files)
	}
}

func TestReleaseHighlights(t *testing.T) {
	input := "- 跳过前言\r\n### 更新亮点\r\n\r\n- 第一条\r\n- [下载](url)\n- " + strings.Repeat("字", 53) + "\n- 第二条\n- 第三条\n- 第四条"
	if got := strings.Join(highlights(input), "/"); got != "第一条/第二条/第三条" {
		t.Fatal(got)
	}
	if len(highlights("### 更新亮点\n### 下载\n- 其他内容")) != 0 {
		t.Fatal("read past section")
	}
}
