package media

import (
	"bytes"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// listPicture reuses the container walkers, but skips lyrics, padding and
// other artwork. An unfamiliar layout returns to the full reader.
func listPicture(path, format string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	r := Record{Tags: Tags{}}
	r.Size, r.Path, r.Format = info.Size(), path, format
	if format == "FLAC" {
		err = flacBlocks(f, &r, false, true)
	} else {
		l := layout{src: f, r: &r, artOnly: true}
		if format == "MP3" {
			err = l.mp3()
		} else {
			err = l.inspect()
		}
	}
	return r.Cover, err
}

// Delay reading the data until the front picture has been identified.
// A file may have several large back, booklet and artist images first.
type pictureFrame struct {
	pos, size int64
	front     bool
}

func (p *pictureFrame) choose(off, n int64, front bool) {
	if p.size == 0 || (!p.front && front) {
		*p = pictureFrame{off, n, front}
	}
}

func (p *pictureFrame) apic(f io.ReaderAt, off, n int64) error {
	if p.front || n == 0 {
		return nil
	}
	h, err := readAt(f, off, min(n, 256))
	if err != nil {
		return err
	}
	i := bytes.IndexByte(h[1:], 0)
	if i < 0 || i+2 >= len(h) {
		return errLayout
	}
	p.choose(off, n, h[i+2] == 3)
	return nil
}
func (p pictureFrame) readAPIC(f io.ReaderAt, r *Record) error {
	if p.size == 0 {
		return nil
	}
	if p.size > MaxCover+65536 {
		return errLayout
	}
	b, err := readAt(f, p.pos, p.size)
	if err != nil {
		return err
	}
	_, rest, _ := bytes.Cut(b[1:], []byte{0})
	if len(rest) < 1 {
		return errLayout
	}
	_, art := splitText(b[0], rest[1:])
	if len(art) > MaxCover {
		return errLayout
	}
	r.Cover, r.HasCover = art, true
	return nil
}

// For large FLAC comment blocks read the key first. Skipping a 4 MiB
// karaoke or Base64 field during indexing takes only a seek.
func scanComments(f io.ReaderAt, pos, n int64, r *Record, artOnly bool) error {
	end := pos + n
	var field [4]byte
	next := func() (int64, error) {
		if end-pos < 4 {
			return 0, errLayout
		}
		if _, e := f.ReadAt(field[:], pos); e != nil {
			return 0, e
		}
		pos += 4
		return int64(le.Uint32(field[:])), nil
	}
	vendor, err := next()
	if err != nil {
		return err
	}
	pos += vendor
	count, err := next()
	if err != nil {
		return err
	}
	var buf [257]byte
	for range count {
		size, e := next()
		if e != nil || size > end-pos {
			return errLayout
		}
		at := pos
		pos += size
		if size == 0 {
			continue
		}
		h := buf[:min(size, int64(len(buf)))]
		if _, e = f.ReadAt(h, at); e != nil {
			return e
		}
		sep := bytes.IndexByte(h, '=')
		if sep < 0 {
			continue
		}
		k := strings.ToUpper(string(h[:sep]))
		if k == "COVERART" || k == "METADATA_BLOCK_PICTURE" {
			// A comment may itself contain the picture. Use the normal
			// decoder so its priority relative to picture blocks is kept.
			if artOnly {
				return errLayout
			}
			r.HasCover = true
			continue
		}
		if artOnly || int64(sep+1) >= size {
			continue
		}
		if IsOriginal(k) {
			r.HasLyrics = true
		}
		if k != "TITLE" && k != "ARTIST" && k != "ALBUM" {
			continue
		}
		value := h[sep+1:]
		if size > int64(len(h)) {
			value, e = readAt(f, at+int64(sep+1), size-int64(sep+1))
			if e != nil {
				return e
			}
		}
		if !utf8.Valid(value) {
			return errLayout
		}
		r.Tags[k] = append(r.Tags[k], string(value))
	}
	return nil
}
