package media

import (
	"bytes"
	"os"
)

// RFC 4867 single-channel storage uses 20 ms frames. Include the per-frame
// TOC octet and reject reserved modes. Estimate long VBR files from the
// bounded prefix, so indexing never walks every frame of a voice recording.
func readAMR(_ *os.File, r *Record, b []byte) error {
	var sizes [16]byte
	var start int
	switch {
	case bytes.HasPrefix(b, []byte("#!AMR\n")):
		start, r.Codec, r.Rate = 6, "AMR-NB", 8000
		sizes = [16]byte{13, 14, 16, 18, 20, 21, 27, 32, 6, 7, 6, 6, 0, 0, 0, 1}
	case bytes.HasPrefix(b, []byte("#!AMR-WB\n")):
		start, r.Codec, r.Rate = 9, "AMR-WB", 16000
		sizes = [16]byte{18, 24, 33, 37, 41, 47, 51, 59, 61, 6, 0, 0, 0, 0, 1, 1}
	default:
		return errLayout
	}
	r.Channels = 1
	var frames int64
	pos := start
	for pos < len(b) {
		c := b[pos]
		size := int(sizes[(c>>3)&15])
		if c&0x83 != 0 || size == 0 || int64(pos+size) > r.Size {
			return errLayout
		}
		pos += size
		frames++
	}
	if frames == 0 {
		return errLayout
	}
	r.Millis = (r.Size - int64(start)) * 20 * frames / int64(pos-start)
	return nil
}
