package organize

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

type Artwork struct {
	Path string
	Data []byte
}

// FolderCover only checks conventional names. Going up one level is
// appropriate for CD1/Disc 2, never for an arbitrary library folder.
func FolderCover(ctx context.Context, path string) (Artwork, error) {
	dirs := []string{filepath.Dir(path)}
	if FolderDisc(path) != "" {
		dirs = append(dirs, filepath.Dir(dirs[0]))
	}
	var bad error
	for _, dir := range dirs {
		for _, name := range []string{"cover", "folder", "front", "album"} {
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif"} {
				if err := ctx.Err(); err != nil {
					return Artwork{}, err
				}
				f := filepath.Join(dir, name+ext)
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
	}
	if bad == nil {
		bad = errors.New("未找到目录封面")
	}
	return Artwork{}, bad
}

func lyricSuffix(key, value string) string {
	kind := lyrics.Detect(value)
	switch key {
	case lyrics.Main, "LYRICS:ECHO", lyrics.Trans, lyrics.Roman, lyrics.Word, lyrics.Kana:
		return lyrics.Suffix(key, kind)
	}
	ext := lyrics.Extension(kind)
	name := compact(strings.TrimPrefix(key, "LYRICS:"))
	if name == "" || len(name) > 64 {
		name = "lyrics"
	}
	return "." + name + "." + ext
}

// Export writes unconverted text and the primary picture. Exclusive creates
// also protect against another application exporting at the same time.
func Export(ctx context.Context, dir string, r media.Record, words, art bool) ([]string, error) {
	format := ""
	if words {
		format = "原文"
	}
	return ExportAs(ctx, dir, r, format, art)
}

// ExportAs writes the original lanes, one converted document, or only a
// cover when format is empty. Conversion never changes the audio record.
func ExportAs(ctx context.Context, dir string, r media.Record, format string, art bool) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []string
	stem := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
	write := func(suffix string, data []byte) error {
		for n := 1; n <= 10000; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			base := stem
			if n > 1 {
				base += fmt.Sprintf(" (%d)", n)
			}
			name := base + suffix
			if !filepath.IsLocal(name) || filepath.Base(name) != name {
				return errors.New("无效导出文件名")
			}
			path := filepath.Join(dir, name)
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if err != nil {
				return err
			}
			_, err = f.Write(data)
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
			if err != nil {
				os.Remove(path)
				return err
			}
			out = append(out, name)
			return nil
		}
		return errors.New("导出文件重名过多")
	}
	switch format {
	case "":
	case "原文":
		for _, key := range r.Tags.LyricsKeys() {
			for _, v := range r.Tags[key] {
				if strings.TrimSpace(v) == "" {
					continue
				}
				if err := write(lyricSuffix(key, v), []byte(lyrics.UTF8Text(v))); err != nil {
					return out, err
				}
			}
		}
	default:
		text, err := convertedLyrics(r, format)
		if err != nil {
			return out, err
		}
		if text != "" {
			if err := write(lyrics.Suffix(lyrics.Main, format), []byte(lyrics.UTF8Text(text))); err != nil {
				return out, err
			}
		}
	}
	if art && len(r.Cover) > 0 {
		mime, err := media.CheckCover(r.Cover)
		if err != nil {
			return out, err
		}
		ext := strings.TrimPrefix(mime, "image/")
		if ext == "jpeg" {
			ext = "jpg"
		}
		if err = write("."+ext, r.Cover); err != nil {
			return out, err
		}
	}
	return out, nil
}
