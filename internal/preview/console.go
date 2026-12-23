package preview

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"meikotag/internal/decoderpath"
)

const (
	snsfVersion = 0x23
	qsfVersion  = 0x41
)

// Only the explicitly staged, CRC-checked files are visible here. The two
// emulators receive a flattened image through stdin, not a directory or
// arbitrary library names. Keep the image for exact seeks by replay.
type consoleProgram struct {
	code, samples, options []byte
	millis, fade           int64
}

func OpenConsole(ctx context.Context, format string, millis int64, stage Stage) (*WavePipe, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	var exe string
	var version byte
	switch format {
	case "SNSF", "MINISNSF":
		exe, version = decoderpath.SNSF(), snsfVersion
		if exe == "" {
			return nil, errors.New("请将 meiko-snsf 放在程序同目录或 snsf 子目录")
		}
	case "QSF", "MINIQSF":
		exe, version = decoderpath.QSF(), qsfVersion
		if exe == "" {
			return nil, errors.New("请将 meiko-qsf 放在程序同目录或 qsf 子目录")
		}
	default:
		return nil, errRender
	}
	dir, e := os.MkdirTemp("", "meikotag-program-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	name, e := stage(ctx, dir)
	if e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	p := consoleProgram{millis: millis}
	l := consoleLoader{ctx: ctx, root: root, p: &p, ver: version, base: -1, left: 64 << 20}
	if e = l.load(name, 0); e != nil {
		return nil, e
	}
	if len(p.code) < 0x8000 || version == qsfVersion && (len(p.samples) == 0 || len(p.options) != 0 && len(p.options) != 11) {
		return nil, errRender
	}
	if p.millis <= 0 {
		p.millis = 180000
	}
	if p.millis > 1800000 {
		p.millis, p.fade = 1800000, 0
	}
	if p.fade >= p.millis {
		p.fade = 0
	}
	d := &WavePipe{ctx: ctx, exe: exe, source: consoleAudio, program: &p}
	if e = d.start(); e != nil {
		return nil, e
	}
	return d, nil
}

func (p *consoleProgram) input(start int64) io.Reader {
	var h [24]byte
	for i, v := range []uint32{uint32(len(p.code)), uint32(len(p.samples)), uint32(len(p.options)), uint32(p.millis), uint32(start), uint32(p.fade)} {
		binary.LittleEndian.PutUint32(h[i*4:], v)
	}
	return io.MultiReader(bytes.NewReader(h[:]), bytes.NewReader(p.code), bytes.NewReader(p.samples), bytes.NewReader(p.options))
}

type consoleLoader struct {
	ctx        context.Context
	root       *os.Root
	p          *consoleProgram
	ver        byte
	base, left int64
	visits     int
}

// The first library is the base. The track overrides it, then numbered
// libraries patch the result in ascending order. Bound repeated references
// independently of the number of unique files allowed during staging.
func (l *consoleLoader) load(name string, depth int) error {
	if e := l.ctx.Err(); e != nil {
		return e
	}
	l.visits++
	if depth > 8 || l.visits > 32 || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:\x00") {
		return errRender
	}
	fi, e := l.root.Lstat(name)
	if e != nil || !fi.Mode().IsRegular() || fi.Size() < 16 || fi.Size() > 128<<20 {
		return errRender
	}
	f, e := l.root.Open(name)
	if e != nil {
		return e
	}
	defer f.Close()
	var h [16]byte
	if _, e = f.ReadAt(h[:], 0); e != nil || string(h[:3]) != "PSF" || h[3] != l.ver {
		return errRender
	}
	le := binary.LittleEndian
	reserved, n := int64(le.Uint32(h[4:])), int64(le.Uint32(h[8:]))
	end := 16 + reserved + n
	if end > fi.Size() || fi.Size()-end > 256<<10 {
		return errRender
	}
	var libs [16]string
	if end < fi.Size() {
		b := make([]byte, fi.Size()-end)
		if _, e = f.ReadAt(b, end); e != nil || !bytes.HasPrefix(b, []byte("[TAG]")) {
			return errRender
		}
		for line := range strings.SplitSeq(string(b[5:]), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			if k == "fade" && depth == 0 {
				var m, s, ms int64
				if _, e := fmt.Sscanf(v, "%d:%d.%d", &m, &s, &ms); e == nil && m >= 0 && m <= 30 && s >= 0 && s < 60 && ms >= 0 && ms < 1000 {
					l.p.fade = (60*m+s)*1000 + ms
				}
			}
			if !strings.HasPrefix(k, "_lib") {
				continue
			}
			idx := 1
			if k != "_lib" {
				idx, e = strconv.Atoi(k[4:])
				if e != nil || idx < 2 || idx > len(libs) {
					return errRender
				}
			}
			if libs[idx-1] != "" || v == "" {
				return errRender
			}
			libs[idx-1] = v
		}
	}
	if libs[0] != "" {
		if e = l.load(libs[0], depth+1); e != nil {
			return e
		}
	}
	if reserved > 0 && l.ver == snsfVersion {
		if e = l.sram(io.NewSectionReader(f, 16, reserved), reserved); e != nil {
			return e
		}
	}
	if n > 0 {
		z, e := zlib.NewReader(io.NewSectionReader(f, 16+reserved, n))
		if e != nil {
			return errRender
		}
		e = l.sections(z)
		closeErr := z.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return errRender
		}
	}
	for _, lib := range libs[1:] {
		if lib != "" {
			if e = l.load(lib, depth+1); e != nil {
				return e
			}
		}
	}
	return nil
}

func (l *consoleLoader) overlay(r io.Reader, dst *[]byte, off, n, limit int64, fill byte) error {
	if off < 0 || off > limit || n < 0 || n > limit-off || n > l.left {
		return errRender
	}
	l.left -= n
	end := int(off + n)
	if end > len(*dst) {
		old := len(*dst)
		*dst = slices.Grow(*dst, end-old)[:end]
		if fill != 0 {
			for i := old; i < int(off); i++ {
				(*dst)[i] = fill
			}
		}
	}
	for n > 0 {
		if e := l.ctx.Err(); e != nil {
			return e
		}
		part := min(n, 64<<10)
		if _, e := io.ReadFull(r, (*dst)[off:off+part]); e != nil {
			return errRender
		}
		n -= part
		off += part
	}
	return nil
}

func (l *consoleLoader) sram(r io.Reader, left int64) error {
	var b [12]byte
	le := binary.LittleEndian
	for blocks := 0; left > 0; blocks++ {
		if blocks >= 4096 || left < 8 {
			return errRender
		}
		if _, e := io.ReadFull(r, b[:8]); e != nil {
			return errRender
		}
		typ, n := le.Uint32(b[:]), int64(le.Uint32(b[4:]))
		left -= 8
		if typ == 0xffffffff && left == 0 {
			return nil
		}
		if typ != 0 || n < 4 || n > left {
			return errRender
		}
		if _, e := io.ReadFull(r, b[8:]); e != nil {
			return errRender
		}
		if e := l.overlay(r, &l.p.samples, int64(le.Uint32(b[8:])), n-4, 128<<10, 0xff); e != nil {
			return e
		}
		left -= n
	}
	return nil
}

func (l *consoleLoader) sections(r io.Reader) error {
	var b [11]byte
	le := binary.LittleEndian
	if l.ver == snsfVersion {
		if _, e := io.ReadFull(r, b[:8]); e != nil {
			return errRender
		}
		off, n := int64(le.Uint32(b[:])), int64(le.Uint32(b[4:]))
		if l.base < 0 {
			l.base = off
		} else {
			off += l.base
		}
		if e := l.overlay(r, &l.p.code, off, n, 8<<20, 0); e != nil {
			return e
		}
		if _, e := io.ReadFull(r, b[:1]); e != io.EOF {
			return errRender
		}
		return nil
	}
	for blocks := 0; blocks < 4096; blocks++ {
		_, e := io.ReadFull(r, b[:])
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return errRender
		}
		off, n := int64(le.Uint32(b[3:])), int64(le.Uint32(b[7:]))
		switch string(b[:3]) {
		case "Z80":
			e = l.overlay(r, &l.p.code, off, n, 1<<20, 0)
		case "SMP":
			e = l.overlay(r, &l.p.samples, off, n, 16<<20, 0)
		case "KEY":
			e = l.overlay(r, &l.p.options, off, n, 11, 0)
		default:
			return errRender
		}
		if e != nil {
			return e
		}
	}
	return errRender
}
