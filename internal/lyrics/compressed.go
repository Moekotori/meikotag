package lyrics

import (
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

var errCompressed = errors.New("压缩歌词损坏、类型不符或含多个文件，请选择单个歌词文件")

func inputExtensions() []string {
	plain := slices.Concat(textExtensions, midiExtensions)
	all := make([]string, 0, 4*len(plain)+1)
	all = append(all, plain...)
	all = append(all, "miz")
	for _, suffix := range []string{".gz", ".bz2", ".zip"} {
		for _, ext := range plain {
			all = append(all, ext+suffix)
		}
	}
	return all
}

// Split one optional archive suffix. The extension belongs to the inner
// name so callers can distinguish "song.lrc.gz" from an unrelated archive.
func inputName(path string) (name, ext, compression string) {
	ext = extension(path)
	switch ext {
	case "gz", "bz2", "zip":
		name = path[:len(path)-len(ext)-1]
		return name, extension(name), ext
	}
	return path, ext, ""
}

// A generic archive is not a lyric. Require the actual inner extension
// before the compression suffix, including when matching sidecar lanes.
func inputType(path string) (string, string, bool) {
	name, ext, kind := inputName(path)
	if kind == "" && ext == "miz" {
		return strings.TrimSuffix(name, filepath.Ext(name)) + ".mid", "miz", true
	}
	return name, kind, textExtension[ext] || slices.Contains(midiExtensions, ext)
}

func unpackLyrics(raw []byte, kind, name string) ([]byte, error) {
	src := bytes.NewReader(raw)
	var stream io.Reader
	switch kind {
	case "miz", "gz":
		g, e := gzip.NewReader(src)
		if e != nil {
			return nil, errCompressed
		}
		defer g.Close()
		g.Multistream(false)
		stream = g
	case "bz2":
		stream = bzip2.NewReader(src)
	case "zip":
		z, e := lyricMember(raw, name)
		if e != nil {
			return nil, e
		}
		defer z.Close()
		stream = z
	default:
		return nil, errCompressed
	}
	data, e := io.ReadAll(io.LimitReader(stream, MaxBytes+1))
	if len(data) > MaxBytes {
		return nil, errors.New("解压后的歌词超过 4 MiB")
	}
	if e != nil || kind != "zip" && src.Len() != 0 {
		return nil, errCompressed
	}
	return data, nil
}

// Only accept a single regular document, never extract to a directory.
// Bound the central directory before asking archive/zip to allocate entries.
func lyricMember(raw []byte, name string) (io.ReadCloser, error) {
	i := bytes.LastIndex(raw, []byte("PK\x05\x06"))
	if i < 0 || len(raw)-i < 22 || int(binary.LittleEndian.Uint16(raw[i+20:])) != len(raw)-i-22 ||
		binary.LittleEndian.Uint32(raw[i+8:]) != 0x10001 || binary.LittleEndian.Uint32(raw[i+12:]) > 1<<16 {
		return nil, errCompressed
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) != 1 {
		return nil, errCompressed
	}
	f := z.File[0]
	if !f.Mode().IsRegular() || f.Flags&1 != 0 || !filepath.IsLocal(f.Name) ||
		!strings.EqualFold(filepath.Ext(f.Name), filepath.Ext(name)) || f.UncompressedSize64 > MaxBytes {
		return nil, errCompressed
	}
	return f.Open()
}
