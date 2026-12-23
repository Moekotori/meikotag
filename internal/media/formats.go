package media

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// These formats have no common, safely editable tag block. A reader must
// check the container, not just the extension. The original is never opened
// for writing. The same reader is used to verify the temporary sidecar.
type extraReader func(*os.File, *Record, []byte) error

var extraReaders = map[string]extraReader{
	"au": readAU, "snd": readAU, "voc": readVOC,
	"amr": readAMR, "awb": readAMR,
	"ac3": readSurround, "eac3": readSurround, "ec3": readSurround, "dts": readSurround,
	"adx": readADX,
	"mod": readModule, "xm": readModule, "it": readModule, "s3m": readModule, "mtm": readModule,
	"nsf": readGameMusic, "nsfe": readNSFE, "gbs": readGameMusic, "spc": readGameMusic, "sid": readGameMusic,
	"vgm": readVGM, "vgz": readVGM,
}

// Records use upper-case format names. Build this index once so even the
// common FLAC/MP3 path doesn't allocate a lower-case copy per lookup.
var extraFormats = func() map[string]extraReader {
	m := make(map[string]extraReader, len(extraReaders))
	for ext, read := range extraReaders {
		m[strings.ToUpper(ext)] = read
	}
	return m
}()

func (r *Record) readExtra(f *os.File, reader extraReader, full bool, side string) error {
	head, err := readAt(f, 0, min(8192, r.Size))
	if err != nil {
		return err
	}
	if err = reader(f, r, head); err != nil {
		return err
	}
	return r.bindSidecar(f, full, side, []byte(r.Codec), head)
}

func headerAt(f *os.File, head []byte, offset, size int64) ([]byte, error) {
	if offset >= 0 && size >= 0 && offset+size <= int64(len(head)) {
		return head[offset : offset+size], nil
	}
	return readAt(f, offset, size)
}

func audioExtensions() []string {
	base := strings.Fields("mp3 flac m4a m4b mp4 m4p aac wav wave rifx rf64 bw64 w64 dsf dff dsd dsdiff iso aif aiff aifc ogg oga opus spx wma asf ape wv mpc tta mp2 tak caf adts bwf fla alac m4r mp4a mp1 mpa mpga vorbis mka webm weba 3ga 3gp 3g2")
	return append(base, slices.Sorted(maps.Keys(extraReaders))...)
}

// A nil reader with a present key means a regular built-in or TagLib
// format. The same lookup checks support and selects a specialized reader.
var audioTypes = func() map[string]extraReader {
	types := make(map[string]extraReader, len(Extensions))
	for _, ext := range Extensions {
		types[ext] = extraReaders[ext]
	}
	return types
}()

func extension(path string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
}
