package playlist

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRelocateReferences(t *testing.T) {
	root := t.TempDir()
	src, dest := filepath.Join(root, "old"), filepath.Join(root, "new", "disc")
	old := filepath.Join(src, "one name.flac")
	next := filepath.Join(dest, "#a & b.flac")
	uri := func(path string) string {
		return "file:///" + strings.NewReplacer(" ", "%20", "#", "%23", "&", "&amp;").Replace(strings.TrimPrefix(filepath.ToSlash(path), "/"))
	}
	lookup := func(path string) (string, int64) {
		if path == old {
			return next, 88
		}
		return "", 0
	}
	for _, v := range []struct {
		ext, input, want string
		hits             int
	}{
		{"m3u8", "one name.flac\nkeep.flac\nhttps://example.org/a\none name.flac\n", "./#a & b.flac\n../../old/keep.flac\nhttps://example.org/a\n./#a & b.flac\n", 2},
		{"xspf", "<track><location>one%20name.flac#t=3</location><location>keep%20me.flac</location></track>", "<track><location>./%23a%20&amp;%20b.flac#t=3</location><location>../../old/keep%20me.flac</location></track>", 1},
		{"xspf", "<track><location>" + uri(old) + "#t=2</location></track>", "<track><location>" + uri(next) + "#t=2</location></track>", 1},
		{"cue", "FILE \"one name.flac\" WAVE\r\nFILE \"other.flac\" WAVE\r\n", "FILE \"./#a & b.flac\" WAVE\r\nFILE \"../../old/other.flac\" WAVE\r\n", 1},
	} {
		out, hits, e := Relocate(t.Context(), filepath.Join(src, "a."+v.ext), filepath.Join(dest, "a."+v.ext), []byte(v.input), lookup)
		if e != nil || string(out) != v.want || hits[88] != v.hits {
			t.Errorf("%s got %q want %q hits %v err %v", v.ext, out, v.want, hits, e)
		}
	}
}
