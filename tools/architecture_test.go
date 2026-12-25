package tools

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Keep direct production imports in sync with MAP.md. Parse all platforms
// and build tags, including the native list and its fallback.
func TestModuleBoundaries(t *testing.T) {
	allowed := map[string][]string{
		"analysis":    {"decoderpath"},
		"decoderpath": nil,
		"filemove":    nil,
		"artwork":     nil,
		"audition":    {"media", "dsd", "preview"},
		"boundedfile": nil,
		"charset":     {"lazyregexp"},
		"lyrics":      {"boundedfile", "lazyregexp", "charset", "filemove"},
		"media":       {"boundedfile", "dsd", "charset", "filemove"},
		"echo":        {"analysis", "lyrics", "media", "charset"},
		"match":       {"media", "lazyregexp"},
		"organize":    {"lyrics", "match", "media", "lazyregexp", "charset"},
		"playlist":    {"charset"},
		"library":     {"echo", "media", "lyrics", "playlist", "filemove"},
		"update":      nil,
		"uiapp":       {"analysis", "artwork", "audition", "boundedfile", "charset", "echo", "library", "lyrics", "match", "media", "organize", "update"},
		"preview":     {"decoderpath"},
		"dsd":         nil,
		"lazyregexp":  nil,
	}
	root := filepath.Join("..", "internal")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		deps, ok := allowed[filepath.ToSlash(dir)]
		if !ok {
			t.Errorf("%s: declare the package boundary here and in MAP.md", path)
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if dep, local := strings.CutPrefix(name, "meikotag/internal/"); local && !slices.Contains(deps, dep) {
				t.Errorf("%s: forbidden dependency on %s (see MAP.md)", path, name)
			}
			const mygo = "github.com/egoist/mygo"
			audioOnly := dir == "audition" && (name == mygo+"/audio" || strings.HasPrefix(name, mygo+"/audio/"))
			if dir != "uiapp" && !audioOnly && (name == mygo || strings.HasPrefix(name, mygo+"/")) {
				t.Errorf("%s: keep MyGo UI in uiapp, audio decoders in audition", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
