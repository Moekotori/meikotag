// Package playlist changes only local file references in a supplied playlist.
// The caller supplies the exact files to move and owns the filesystem commit.
package playlist

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Lookup maps a cleaned absolute path to its new leaf name or absolute path
// and the associated library track. Zero means no change.
type Lookup func(string) (leaf string, id int64)

const MaxBytes = 16 << 20

func Extensions() []string {
	return []string{"m3u", "m3u8", "pls", "xspf", "wpl", "zpl", "asx", "cue",
		"ram", "wax", "wvx", "wmx", "smil", "sml", "b4s", "jspf"}
}

func Supported(path string) bool {
	return slices.Contains(Extensions(), strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

type rewrite struct {
	data   []byte
	dir    string
	output string // optional base of a relocated playlist
	lookup Lookup
	counts map[int64]int
	out    bytes.Buffer
	pos    int
}

func (r *rewrite) replace(start, end int, value string) error {
	if start < r.pos || end < start || end > len(r.data) || len(value)+r.out.Len()+start-r.pos > MaxBytes*2 {
		return errors.New("歌单长度或字段位置异常")
	}
	r.out.Write(r.data[r.pos:start])
	r.out.WriteString(value)
	r.pos = end
	return nil
}

// Rewrite preserves the original encoding, line endings and all bytes outside
// path tokens. Only complete paths resolving to an explicit move are edited.
func Rewrite(ctx context.Context, path string, raw []byte, lookup Lookup) ([]byte, map[int64]int, error) {
	return rewriteAt(ctx, path, "", raw, lookup)
}

// Relocate updates selected references in a copy of a playlist. Unselected
// relative paths must keep pointing to the original files from the new base.
// Absolute paths from other volumes and non-file URLs remain usable.
func Relocate(ctx context.Context, path, destination string, raw []byte, lookup Lookup) ([]byte, map[int64]int, error) {
	if !filepath.IsAbs(path) || !filepath.IsAbs(destination) || !strings.EqualFold(filepath.Ext(path), filepath.Ext(destination)) {
		return nil, nil, errors.New("歌单路径或格式不一致")
	}
	return rewriteAt(ctx, path, filepath.Dir(destination), raw, lookup)
}
func rewriteAt(ctx context.Context, path, output string, raw []byte, lookup Lookup) ([]byte, map[int64]int, error) {
	if len(raw) > MaxBytes {
		return nil, nil, errors.New("歌单超过 16 MiB")
	}
	data, codec, err := decode(raw)
	if err != nil {
		return nil, nil, err
	}
	r := rewrite{data: data, dir: filepath.Dir(path), output: output, lookup: lookup, counts: map[int64]int{}}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".cue":
		err = r.cue(ctx)
	case ".m3u", ".m3u8", ".ram":
		err = r.lines(ctx, "")
	case ".pls":
		err = r.lines(ctx, "file")
	case ".asx", ".wax", ".wvx", ".wmx":
		first, _, _ := bytes.Cut(bytes.TrimSpace(data), []byte{'\n'})
		if bytes.EqualFold(bytes.TrimSpace(first), []byte("[reference]")) {
			err = r.lines(ctx, "ref")
		} else {
			err = r.xml(ctx, ".asx")
		}
	case ".jspf":
		err = r.jspf(ctx)
	case ".xspf", ".wpl", ".zpl", ".smil", ".sml", ".b4s":
		err = r.xml(ctx, ext)
	default:
		err = errors.New("无法识别的歌单格式")
	}
	if err != nil {
		return nil, r.counts, err
	}
	if len(r.counts) == 0 && r.pos == 0 {
		return raw, nil, nil
	}
	r.out.Write(data[r.pos:])
	result, err := codec.encodeChecked(r.out.Bytes())
	if len(result) > MaxBytes {
		return nil, r.counts, errors.New("改名后的歌单超过 16 MiB")
	}
	return result, r.counts, err
}

func (r *rewrite) lines(ctx context.Context, prefix string) error {
	for i := 0; i < len(r.data); {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := bytes.IndexAny(r.data[i:], "\r\n")
		if end < 0 {
			end = len(r.data) - i
		}
		start := i
		end += i
		i = end + 1
		line := bytes.TrimSpace(r.data[start:end])
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if prefix != "" {
			key, val, ok := bytes.Cut(line, []byte("="))
			key = bytes.TrimSpace(key)
			if !ok || len(key) <= len(prefix) || !bytes.EqualFold(key[:len(prefix)], []byte(prefix)) || len(bytes.Trim(key[len(prefix):], "0123456789")) != 0 {
				continue
			}
			line = bytes.TrimSpace(val)
		}
		if len(line) >= 2 && (line[0] == '"' || line[0] == '\'') && line[len(line)-1] == line[0] {
			line = line[1 : len(line)-1]
		}
		if len(line) == 0 {
			continue
		}
		value, found := r.reference(string(line), playlistPath)
		if !found {
			continue
		}
		at := start + bytes.Index(r.data[start:end], line)
		if err := r.replace(at, at+len(line), value); err != nil {
			return err
		}
	}
	return nil
}

type referenceKind int

const (
	playlistPath referenceKind = iota
	fileURI
	cuePath // percent escapes are literal parts of a CUE file name
)

// Keep the user's directory spelling (relative segments, slash direction,
// network shares and file URI authority). A template never changes directory.
func (r *rewrite) reference(ref string, kind referenceKind) (string, bool) {
	uri := kind == fileURI
	if len(ref) == 0 || len(ref) > 131072 {
		return "", false
	}
	slash := strings.ReplaceAll(ref, "\\", "/")
	isFile := len(slash) >= 5 && strings.EqualFold(slash[:5], "file:")
	if isFile && kind == cuePath {
		return "", false
	}
	if !isFile {
		if i := strings.IndexByte(slash, ':'); i >= 0 && !(i == 1 && len(slash) > 2 && slash[2] == '/') {
			return "", false
		}
	}
	rawPath := slash
	tail := ""
	if isFile || uri {
		if i := strings.IndexAny(rawPath, "?#"); i >= 0 {
			rawPath, tail = rawPath[:i], ref[i:]
		}
	}
	rawLeaf := rawPath[strings.LastIndexByte(rawPath, '/')+1:]
	if rawLeaf == "" {
		return "", false
	}
	prefix := ref[:len(rawPath)-len(rawLeaf)]
	if isFile {
		rawPath = rawPath[5:]
		switch {
		case strings.HasPrefix(rawPath, "///"):
			rawPath = rawPath[2:]
		case len(rawPath) >= 12 && strings.EqualFold(rawPath[:12], "//localhost/"):
			rawPath = rawPath[11:]
		case len(rawPath) > 4 && strings.HasPrefix(rawPath, "//") && rawPath[3] == ':':
			rawPath = rawPath[2:]
		}
		if !strings.Contains(prefix, "/") && !strings.Contains(prefix, "\\") {
			prefix = ref[:5]
		}
	}
	for pass := 0; pass < 2; pass++ {
		escaped := isFile || uri || pass == 1
		p := rawPath
		if escaped {
			leaf, err := url.PathUnescape(rawLeaf)
			if err != nil || strings.ContainsAny(leaf, "/\\\x00") {
				return "", false
			}
			p, err = url.PathUnescape(p)
			if err != nil || strings.ContainsRune(p, 0) {
				return "", false
			}
		}
		if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		p = filepath.FromSlash(p)
		relative := !filepath.IsAbs(p)
		if relative {
			if runtime.GOOS == "windows" && strings.HasPrefix(p, "\\") {
				p = filepath.VolumeName(r.dir) + p
			} else {
				p = filepath.Join(r.dir, p)
			}
		}
		p = filepath.Clean(p)
		leaf, id := r.lookup(p)
		if r.output != "" {
			// Test escaped references before treating a literal % as an
			// unselected file. Do not decode CUE operands.
			if id == 0 && !escaped && kind != cuePath && strings.Contains(rawPath, "%") {
				if decoded, e := url.PathUnescape(p); e == nil {
					if other, n := r.lookup(filepath.Clean(decoded)); n != 0 {
						leaf, id = other, n
					}
				}
			}
			if id == 0 {
				if !relative || isFile || r.output == r.dir {
					return "", false
				}
				leaf = p
			} else if !filepath.IsAbs(leaf) {
				leaf = filepath.Join(filepath.Dir(p), leaf)
			}
			if !isFile {
				if rel, err := RelativeEntry(r.output, leaf); err == nil {
					if id != 0 {
						r.counts[id]++
					}
					if uri {
						u := url.URL{Path: rel}
						return u.String() + tail, true
					}
					return rel, true
				}
			}
		}
		if id != 0 || r.output != "" && leaf != "" {
			// A migrated playlist can reference a different volume. Leave the
			// same-directory rename and its original spelling untouched.
			if filepath.IsAbs(leaf) {
				if id != 0 {
					r.counts[id]++
				}
				if isFile || uri {
					dst := filepath.ToSlash(leaf)
					if !strings.HasPrefix(dst, "/") {
						dst = "/" + dst
					}
					u := url.URL{Scheme: "file", Path: dst}
					if strings.HasPrefix(dst, "//") {
						u.Host, u.Path, _ = strings.Cut(dst[2:], "/")
						u.Path = "/" + u.Path
					}
					return u.String() + tail, true
				}
				return leaf, true
			}
			if escaped {
				leaf = url.PathEscape(leaf)
			}
			if kind != cuePath && prefix == "" && strings.HasPrefix(leaf, "#") {
				prefix = "./"
			}
			r.counts[id]++
			return prefix + leaf + tail, true
		}
		if kind == cuePath || escaped || !strings.Contains(rawPath, "%") {
			break
		}
	}
	return "", false
}
