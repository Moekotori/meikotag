package organize

import (
	"context"
	"errors"
	"io"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"meikotag/internal/media"
)

// FolderCover only checks conventional names. Going up one level is
// appropriate for CD1/Disc 2, never for an arbitrary library folder.
func FolderCover(ctx context.Context, path string) (Artwork, error) {
	dirs := []string{filepath.Dir(path)}
	if FolderDisc(path) != "" {
		dirs = append(dirs, filepath.Dir(dirs[0]))
	}
	var bad error
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return Artwork{}, err
		}
		for name := range coverNames(dir) {
			if err := ctx.Err(); err != nil {
				return Artwork{}, err
			}
			f := filepath.Join(dir, name)
			fi, err := os.Lstat(f)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				bad = err
				continue
			}
			if !fi.Mode().IsRegular() || fi.Size() > media.MaxCover {
				bad = errors.New("目录封面不是普通文件或超过 20 MiB")
				continue
			}
			data, err := media.LoadCover(f)
			if err == nil {
				return Artwork{Path: f, Data: data}, nil
			}
			bad = err
		}
	}
	if bad == nil {
		bad = errors.New("未找到目录封面")
	}
	return Artwork{}, bad
}

// One bounded directory page handles mixed-case names on Unix. In a
// very large folder use direct probes, never walk a music library per song.
func coverNames(dir string) iter.Seq[string] {
	return func(yield func(string) bool) {
		var spellings map[string]string
		if runtime.GOOS != "windows" {
			if f, err := os.Open(dir); err == nil {
				const limit = 256
				names, err := f.Readdirnames(limit)
				f.Close()
				if len(names) < limit && (err == nil || err == io.EOF) {
					spellings = make(map[string]string)
					for _, name := range names {
						if len(name) < 9 || len(name) > 11 || name[0] == '.' {
							continue
						}
						key := strings.ToLower(name)
						switch strings.TrimSuffix(key, filepath.Ext(key)) {
						case "cover", "folder", "front", "album":
							if prev := spellings[key]; prev == "" || name == key || prev != key && name < prev {
								spellings[key] = name
							}
						}
					}
				}
			}
		}
		for _, stem := range []string{"cover", "folder", "front", "album"} {
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif"} {
				name := stem + ext
				if spellings != nil {
					if actual := spellings[name]; actual != "" && !yield(actual) {
						return
					}
					continue
				}
				if !yield(name) {
					return
				}
				if runtime.GOOS != "windows" {
					title := strings.ToUpper(stem[:1]) + stem[1:]
					upper := strings.ToUpper(ext)
					if !yield(title+ext) || !yield(stem+upper) || !yield(title+upper) || !yield(strings.ToUpper(stem)+upper) {
						return
					}
				}
			}
		}
	}
}
