package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

var errProgramReference = errors.New("音源需要有效的同目录配套库，无法使用跨目录、链接或循环引用")

type programStage struct {
	ctx     context.Context
	source  *os.Root
	dir     string
	version byte
	files   map[string]string
	left    int64
	buf     []byte
}

// Staging is invoked only on explicit playback. The renderer receives
// a fresh, private copy with generated filenames and only playback options.
// A scan, save or tag read never opens any file referenced by an input.
func (r Record) stageProgram(ctx context.Context, dir string) (string, error) {
	ver := psfVersions[r.Format]
	if ver == 0 || !filepath.IsAbs(r.Path) {
		return "", errProgramReference
	}
	root, e := os.OpenRoot(filepath.Dir(r.Path))
	if e != nil {
		return "", e
	}
	defer root.Close()
	s := programStage{ctx: ctx, source: root, dir: dir, version: ver, files: make(map[string]string), left: 128 << 20, buf: make([]byte, 64<<10)}
	return s.stage(filepath.Base(r.Path), 0)
}

func (s *programStage) stage(name string, depth int) (string, error) {
	if e := s.ctx.Err(); e != nil {
		return "", e
	}
	if depth > 8 || !utf8.ValidString(name) || !filepath.IsLocal(name) || name != filepath.Base(name) || strings.ContainsAny(name, "/\\:\r\n\x00") || strings.HasSuffix(name, ".") || strings.TrimSpace(name) != name {
		return "", errProgramReference
	}
	if depth > 0 {
		switch extension(name) {
		case "lib", "psflib", "psf1lib", "psf2lib", "usflib", "gsflib", "2sflib", "ncsflib", "ssflib", "dsflib", "snsflib", "qsflib":
		default:
			if psfVersions[fileFormat(name)] != s.version && !(extension(name) == "dsf" && s.version == 0x12) {
				return "", errProgramReference
			}
		}
	}
	if saved, ok := s.files[name]; ok {
		if saved == "" {
			return "", errProgramReference
		}
		return saved, nil
	}
	if len(s.files) >= 16 {
		return "", errProgramReference
	}
	fi, e := s.source.Lstat(name)
	if e != nil || !fi.Mode().IsRegular() || fi.Size() < 16 || fi.Size() > s.left {
		return "", errProgramReference
	}
	f, e := s.source.Open(name)
	if e != nil {
		return "", errProgramReference
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(fi, current) || current.Size() != fi.Size() {
		return "", errProgramReference
	}
	b, e := readAt(f, 0, 16)
	if e != nil || string(b[:3]) != "PSF" || b[3] != s.version {
		return "", errProgramReference
	}
	at := 16 + int64(le.Uint32(b[4:]))
	n := at + int64(le.Uint32(b[8:]))
	if n > fi.Size() || fi.Size()-n > 256<<10 {
		return "", errLayout
	}
	s.left -= fi.Size()
	outname := "play." + extension(name)
	if depth > 0 {
		outname = "lib" + strconv.Itoa(len(s.files)) + "." + extension(name)
	}
	s.files[name] = ""
	var opts bytes.Buffer
	opts.WriteString("[TAG]")
	if fi.Size() > n {
		tags, e := readAt(f, n, fi.Size()-n)
		if e != nil {
			return "", e
		}
		if !bytes.HasPrefix(tags, []byte("[TAG]")) {
			return "", errLayout
		}
		if e = s.options(&opts, bytes.TrimRight(tags[5:], "\x00"), depth); e != nil {
			return "", e
		}
	}
	dst, e := os.OpenFile(filepath.Join(s.dir, outname), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	defer func() {
		if dst != nil {
			dst.Close()
		}
	}()
	crc := crc32.NewIEEE()
	for off := int64(0); off < n; {
		if e = s.ctx.Err(); e != nil {
			return "", e
		}
		buf := s.buf[:min(n-off, int64(len(s.buf)))]
		if _, e = f.ReadAt(buf, off); e != nil {
			return "", e
		}
		if off == 0 && !bytes.Equal(buf[:16], b) {
			return "", ErrChanged
		}
		if off+int64(len(buf)) > at {
			crc.Write(buf[max(0, at-off):])
		}
		if _, e = dst.Write(buf); e != nil {
			return "", e
		}
		off += int64(len(buf))
	}
	if crc.Sum32() != le.Uint32(b[12:]) {
		return "", errors.New("游戏音源的数据校验失败")
	}
	if opts.Len() > 5 {
		if _, e = io.Copy(dst, &opts); e != nil {
			return "", e
		}
	}
	e = dst.Close()
	dst = nil
	if e != nil {
		return "", e
	}
	s.files[name] = outname
	return outname, nil
}

func (s *programStage) options(out *bytes.Buffer, tags []byte, depth int) error {
	for line := range bytes.SplitSeq(tags, []byte{'\n'}) {
		k, v, ok := bytes.Cut(line, []byte{'='})
		if !ok || len(k) > 32 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(string(k)))
		value := string(bytes.TrimSpace(v))
		switch key {
		case "length", "fade":
			ms := gameTime(value)
			if ms <= 0 || ms > 30*60*1000 {
				continue
			}
			fmt.Fprintf(out, "%s=%d:%02d.%03d\n", key, ms/60000, ms/1000%60, ms%1000)
		case "_enablecompare", "_enablefifofull", "_refresh", "_frames", "_sync", "_clockdown", "_vio2sf_sync_type", "_vio2sf_arm9_clockdown_level", "_vio2sf_arm7_clockdown_level", "_64thbug":
			if n, e := strconv.ParseInt(value, 10, 32); e == nil {
				fmt.Fprintf(out, "%s=%d\n", key, n)
			}
		default:
			if !strings.HasPrefix(key, "_lib") {
				continue
			}
			if key != "_lib" {
				n, e := strconv.ParseUint(key[4:], 10, 8)
				if e != nil || n < 2 || n > 16 {
					return errProgramReference
				}
				key = "_lib" + strconv.Itoa(int(n))
			}
			if len(value) > 255 {
				return errProgramReference
			}
			name, e := s.stage(value, depth+1)
			if e != nil {
				return e
			}
			fmt.Fprintf(out, "%s=%s\n", key, name)
		}
	}
	return nil
}

// CanRenderChip is shared by the fallback selector and the staging
// whitelist. Never pass an arbitrary file or playlist to a renderer.
func (r Record) CanRenderChip() bool {
	switch r.Format {
	case "SID", "NSF", "NSFE", "GBS", "SPC", "SAP", "HES", "KSS", "AY", "GYM", "VGM", "VGZ",
		"MOD", "NST", "WOW", "XM", "IT", "S3M", "MTM", "MPTM", "669", "STM", "STX", "FAR", "PTM", "AMF", "ULT",
		"GDM", "IMF", "ICE", "MTN", "DIGI", "MDL", "DTM", "DBM", "OKT", "EMOD", "PSM", "MED", "MMD0", "MMD1", "MMD2", "MMD3":
		return true
	}
	return r.SoundProgram()
}

// StageChip keeps the helper's current directory, configuration, source,
// and render target separate from the user's music directory.
func (r Record) StageChip(ctx context.Context, dir string) (string, error) {
	if r.SoundProgram() {
		return r.stageProgram(ctx, dir)
	}
	if !r.CanRenderChip() || !filepath.IsAbs(r.Path) || fileFormat(r.Path) != r.Format {
		return "", errLayout
	}
	f, e := os.Open(r.Path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64<<20 {
		return "", errLayout
	}
	test := Record{Summary: Summary{Stamp: Stamp{Size: info.Size()}, Format: r.Format}, Tags: Tags{}}
	b, e := readAt(f, 0, min(info.Size(), 8192))
	if e != nil {
		return "", e
	}
	if e = extraFormats[r.Format](f, &test, b); e != nil {
		return "", e
	}
	name := "play." + extension(r.Path)
	out, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	if e = copySections(ctx, out, f, info.Size(), nil); e != nil {
		out.Close()
		return "", e
	}
	return name, out.Close()
}
