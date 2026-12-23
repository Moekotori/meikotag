package media

import (
	"bytes"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

func TestStageProgram(t *testing.T) {
	dir := t.TempDir()
	src := func(name, refs string, payload []byte) string {
		path := filepath.Join(dir, name)
		b := make([]byte, 16)
		copy(b, "PSF\x01")
		le.PutUint32(b[8:], uint32(len(payload)))
		le.PutUint32(b[12:], crc32.ChecksumIEEE(payload))
		b = append(b, payload...)
		b = append(b, "[TAG]title=Notes\nlength=0:03\n"...)
		if e := os.WriteFile(path, append(b, refs...), 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	write := func(target string) Record {
		r, e := Read(src("01.minipsf", "_lib="+target+"\n", nil))
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	lib := src("伴奏.psflib", "", []byte("testdata"))
	r := write("伴奏.psflib")
	dst := t.TempDir()
	name, e := r.StageChip(t.Context(), dst)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(dst, name))
	if e != nil || !bytes.Contains(b, []byte("_lib=lib1.psflib\n")) || bytes.Contains(b, []byte("Notes")) || !bytes.Contains(b, []byte("length=0:03.000")) {
		t.Fatalf("stage %q %v", b, e)
	}
	for _, ref := range []string{"../伴奏.psflib", "..\\伴奏.psflib", lib, "01.minipsf", "missing.psflib", "http://example.invalid/part", "C:file.psflib", "file.jpg"} {
		if _, e := write(ref).StageChip(t.Context(), t.TempDir()); !errors.Is(e, errProgramReference) {
			t.Fatalf("reference %q: %v", ref, e)
		}
	}
	src("伴奏.psflib", "_lib=01.minipsf\n", []byte("testdata"))
	if _, e := write("伴奏.psflib").StageChip(t.Context(), t.TempDir()); !errors.Is(e, errProgramReference) {
		t.Fatalf("cycle %v", e)
	}
	src("伴奏.psflib", "", make([]byte, 10000))
	data, e := os.ReadFile(lib)
	if e != nil {
		t.Fatal(e)
	}
	data[9067]++
	if e = os.WriteFile(lib, data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := write("伴奏.psflib").StageChip(t.Context(), t.TempDir()); e == nil {
		t.Fatal("accepted damaged program")
	}
}
