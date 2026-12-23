package media

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"

	"meikotag/internal/charset"
)

// VGM offsets are relative to the field holding the offset, even in VGZ.
// Stream past compressed commands only for nearby tags. Never decompress a
// large command stream into memory to retrieve a title.
func readVGM(f *os.File, r *Record, head []byte) error {
	const maxSkip = 4 << 20
	const maxGD3 = 256 << 10
	var zipped *gzip.Reader
	size := r.Size
	b := head
	if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
		r.vgz = true
		end, err := headerAt(f, head, r.Size-4, 4)
		if err != nil {
			return errLayout
		}
		size = int64(le.Uint32(end))
		zipped, err = gzip.NewReader(io.NewSectionReader(f, 0, min(r.Size, maxSkip+maxGD3+65536)))
		if err != nil {
			return errLayout
		}
		defer zipped.Close()
		zipped.Multistream(false)
		b = make([]byte, 64)
		if _, err = io.ReadFull(zipped, b); err != nil {
			return errLayout
		}
	}
	if len(b) < 64 || string(b[:4]) != "Vgm " || int64(le.Uint32(b[4:]))+4 != size {
		return errLayout
	}
	version := le.Uint32(b[8:])
	if version < 0x100 || version >= 0x200 {
		return errLayout
	}
	start := int64(64)
	if version >= 0x150 && le.Uint32(b[52:]) != 0 {
		start = 52 + int64(le.Uint32(b[52:]))
	}
	if start < 64 || start >= size {
		return errLayout
	}
	r.Codec = "VGM"
	// 44,100 ticks/s is a timeline, not the output sample rate of a chip.
	r.Millis = int64(le.Uint32(b[24:])) * 1000 / 44100
	if le.Uint32(b[20:]) == 0 {
		return nil
	}
	at := 20 + int64(le.Uint32(b[20:]))
	if at <= start || at+12 > size {
		return errLayout
	}
	if zipped != nil {
		if at > maxSkip {
			return nil
		}
		if _, e := io.CopyN(io.Discard, zipped, at-64); e != nil {
			return errLayout
		}
	}
	read := func(offset, n int64) ([]byte, error) {
		if zipped == nil {
			return headerAt(f, head, offset, n)
		}
		v := make([]byte, n)
		_, err := io.ReadFull(zipped, v)
		return v, err
	}
	h, e := read(at, 12)
	if e != nil || string(h[:4]) != "Gd3 " {
		return errLayout
	}
	n := int64(le.Uint32(h[8:]))
	if n%2 != 0 || n > size-at-12 {
		return errLayout
	}
	if n > maxGD3 || le.Uint32(h[4:]) != 0x100 {
		return nil
	}
	body, e := read(at+12, n)
	if e != nil {
		return errLayout
	}
	if zipped != nil && at+12+n == size {
		var extra [1]byte
		if _, e := zipped.Read(extra[:]); e != io.EOF {
			return errLayout
		}
	}
	var fields [11]string
	for i := range fields {
		end := 0
		for end+2 <= len(body) && le.Uint16(body[end:]) != 0 {
			end += 2
		}
		if end+2 > len(body) {
			return errLayout
		}
		value, _, err := charset.Decode(body[:end], "UTF-16 LE", maxGD3*2)
		if err != nil {
			return errLayout
		}
		fields[i] = strings.TrimSpace(string(value))
		body = body[end+2:]
	}
	for i, k := range []string{"TITLE", "ALBUM", "GAME_SYSTEM", "ARTIST"} {
		en, original := fields[i*2], fields[i*2+1]
		r.setDiscTag(k, en)
		r.setDiscTag(k, original)
		if en != "" && original != en {
			r.setDiscTag(k+":ORIGINAL", original)
		}
	}
	r.setDiscTag("DATE", fields[8])
	r.setDiscTag("ENCODEDBY", fields[9])
	r.setDiscTag("COMMENT", fields[10])
	return nil
}
