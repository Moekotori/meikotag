package media

import (
	"bytes"
	"encoding/base64"
	"io"
	"strings"
)

// A short read window amortizes frame-header reads. Skipping a large APIC
// or FLAC picture uses an offset, never a read of the payload.
type window struct {
	f      io.ReaderAt
	b      []byte
	offset int64
}

func (w *window) ReadAt(dst []byte, off int64) (int, error) {
	if len(dst) > 8192 {
		return w.f.ReadAt(dst, off)
	}
	b, err := w.view(off, int64(len(dst)))
	return copy(dst, b), err
}

// view is read-only and valid only until the next window access. Keep all
// returned record data (especially cover bytes) on the owning readAt path.
func (w *window) view(off, size int64) ([]byte, error) {
	if off < 0 || size < 0 {
		return nil, errLayout
	}
	if size > 8192 {
		return readAt(w.f, off, size)
	}
	if off < w.offset || off-w.offset > int64(len(w.b))-size {
		if w.b == nil {
			w.b = make([]byte, 8192)
		}
		n, err := w.f.ReadAt(w.b[:cap(w.b)], off)
		w.offset = off
		w.b = w.b[:n]
		if int64(n) < size {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	at := off - w.offset
	return w.b[at : at+size : at+size], nil
}

type id3ScanMode byte

const (
	scanSummary id3ScanMode = iota
	scanArtwork
	scanFields
	scanFieldsAndStream
)

func scanID3(f io.ReaderAt, off, n int64, r *Record, artOnly bool) error {
	w := borrowWindow(f)
	defer w.release()
	mode := scanSummary
	if artOnly {
		mode = scanArtwork
	}
	return scanID3Window(w, off, n, r, mode)
}

func scanID3Window(w *window, off, n int64, r *Record, mode id3ScanMode) error {
	var pic pictureFrame
	h, e := w.view(off, 10)
	if e != nil || (string(h[:3]) != "ID3" && !(string(h[:3]) == "ea3" && (r.Format == "OMA" || r.Format == "AA3" || r.Format == "OMG"))) || h[3] < 3 || h[3] > 4 || h[5] != 0 {
		return errLayout
	}
	size := syncSize(h[6:])
	fields := mode == scanFields || mode == scanFieldsAndStream
	if size < 0 || size+10 > n || fields && size+10 > maxBlock {
		return errLayout
	}
	tag := idTag{version: h[3]}
	pos := off + 10
	limit := pos + size
	for i := 0; pos+10 <= limit; i++ {
		if i > 8192 {
			return errLayout
		}
		hdr, e := w.view(pos, 10)
		if e != nil {
			return e
		}
		if hdr[0] == 0 {
			break
		}
		name := string(hdr[:4])
		l := int64(be.Uint32(hdr[4:]))
		if tag.version == 4 {
			l = syncSize(hdr[4:])
		}
		pos += 10
		if l < 0 || l > limit-pos {
			return errLayout
		}
		if mode == scanArtwork {
			if name == "APIC" {
				if hdr[9] != 0 {
					return errLayout
				}
				if err := pic.apic(w, pos, l); err != nil {
					return err
				}
				if pic.front {
					break
				}
			}
			pos += l
			continue
		}
		if fields {
			if hdr[9] != 0 {
				return errLayout
			}
			if name[0] == 'T' || name == "COMM" || name == "POPM" || name == "UFID" || name == "IPLS" || name == "MVNM" || name == "MVIN" {
				b, err := w.view(pos, l)
				if err != nil {
					return err
				}
				key := tag.decodeFrame(name, b, r, true)
				if name == "TXXX" && IsOriginal(key) {
					r.HasLyrics = true
				}
				pos += l
				continue
			}
			if mode == scanFields {
				pos += l
				continue
			}
		}
		switch name {
		case "APIC":
			r.HasCover = true
		case "SYLT":
			r.HasLyrics = true
		case "USLT":
			if l >= 4 && hdr[9] == 0 {
				// Most descriptors end within the already cached header.
				// Only refill the window if the terminator is still missing.
				b, err := w.view(pos, min(l, 256))
				if err != nil {
					return err
				}
				desc, rest := splitText(b[0], b[4:])
				if rest == nil && l > int64(len(b)) {
					b, err = w.view(pos, min(l, 8192))
					if err != nil {
						return err
					}
					desc, rest = splitText(b[0], b[4:])
				}
				if (len(rest) > 0 || l > int64(len(b))) && IsOriginal("LYRICS:"+desc) {
					r.HasLyrics = true
				}
			}
		case "TIT2", "TPE1", "TALB", "TXXX":
			if l > 1 && hdr[9] == 0 {
				b, err := w.view(pos, min(l, 8192))
				if err != nil {
					return err
				}
				if name == "TXXX" {
					key, _ := splitText(b[0], b[1:])
					if IsOriginal(key) {
						r.HasLyrics = true
					}
				} else {
					key := id3Keys[name]
					r.Tags[key] = append(r.Tags[key], decodeValues(b[0], b[1:])...)
				}
			}
		}
		pos += l
	}
	if fields {
		tag.finishFields(r)
	}
	return pic.readAPIC(w, r)
}
func scanMPEG(f io.ReaderAt, r *Record, mode id3ScanMode) error {
	w := borrowWindow(f)
	defer w.release()
	start, end := int64(0), r.Size
	fields := mode == scanFields || mode == scanFieldsAndStream
	if fields && end < 128 {
		return errLayout
	}
	var tail []byte
	if end >= 128 {
		var err error
		tail, err = readAt(f, end-128, 128)
		if err != nil {
			return err
		}
		if fields && (string(tail[:3]) == "TAG" || string(tail[96:104]) == "APETAGEX") {
			return errLayout
		}
	}
	header, e := w.view(0, 10)
	if e != nil {
		return e
	}
	if err := checkMPEGHeader(header); err != nil {
		return err
	}
	if string(header[:3]) == "ID3" {
		start = 10 + syncSize(header[6:])
		if err := scanID3Window(w, 0, r.Size, r, mode); err != nil {
			return err
		}
	} else if fields {
		return errLayout
	}
	if tail != nil && string(tail[:3]) == "TAG" {
		end -= 128
		readV1(tail, r, false)
	}
	if mode == scanFields {
		return nil
	}
	return mpegStream(w, r, start, end)
}

// Compressed data in a renamed container can contain accidental sync
// words. Never treat those as permission to prefix the file with ID3.
func checkMPEGHeader(header []byte) error {
	switch string(header[:4]) {
	case "RIFF", "RIFX", "RF64", "BW64", "OggS", "fLaC", "FORM", "\x1a\x45\xdf\xa3":
		return ErrInvalidAudio
	}
	if string(header[4:8]) == "ftyp" {
		return ErrInvalidAudio
	}
	return nil
}

func mpegStream(w *window, r *Record, start, end int64) error {
	if start < 0 || end-start < 24 {
		return ErrInvalidAudio
	}
	n := min(int64(4096), end-start)
	// Reuse a cached prefix when possible. A cold audio read only needs
	// 4 KiB, even when the window normally reads ahead twice that much.
	if start < w.offset || start-w.offset > int64(len(w.b))-n {
		w.offset = start
		w.b = w.b[:n]
		if _, err := w.f.ReadAt(w.b, start); err != nil {
			return err
		}
	}
	b := w.b[start-w.offset:][:n]
	completeWindow := int64(len(b)) == end-start
	for len(b) >= 4 {
		h := be.Uint32(b)
		ver, layer, br, sr := (h>>19)&3, (h>>17)&3, (h>>12)&15, (h>>10)&3
		if r.Format != "MP3" && (layer == 3 || layer == 2) && h&0xffe00000 == 0xffe00000 && ver != 1 && br > 0 && br < 15 && sr < 3 {
			// MPEG Layer I uses four-byte slots and 384 samples per frame.
			// Layer II uses one-byte slots and 1152 samples per frame.
			rate := []int{44100, 48000, 32000}[sr]
			speed := int(br) * 32
			if layer == 2 {
				speed = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384}[br]
			}
			if ver != 3 {
				rate /= 2
				if ver == 0 {
					rate /= 2
				}
				speed = []int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}[br]
				if layer == 2 {
					speed = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
				}
			}
			next := 4 * (12000*speed/rate + int(h>>9&1))
			if layer == 2 {
				next = 144000*speed/rate + int(h>>9&1)
			}
			if next+4 > len(b) || (be.Uint32(b[next:])^h)&0xfffe0c00 != 0 {
				return errLayout
			}
			r.Codec = "MP1"
			if layer == 2 {
				r.Codec = "MP2"
			}
			r.Rate, r.Kbps, r.Channels = rate, speed, 2
			if h>>6&3 == 3 {
				r.Channels = 1
			}
			r.Millis = (end - start) * 8 / int64(speed)
			return nil
		}
		if h&0xffe00000 == 0xffe00000 && ver != 1 && layer == 1 && br > 0 && br < 15 && sr < 3 {
			rate := []int{44100, 48000, 32000}[sr]
			speed := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[br]
			samples := 1152
			side := 32
			mono := ((h >> 6) & 3) == 3
			if mono {
				side = 17
			}
			if ver != 3 {
				if ver == 0 {
					rate /= 4
				} else {
					rate /= 2
				}
				speed = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
				samples = 576
				side = 17
				if mono {
					side = 9
				}
			}
			// Validate frame boundaries in the existing read window. VBR
			// may change the bitrate and padding on every frame.
			next := samples/8*1000*speed/rate + int(h>>9&1)
			if int64(next) != end-start && (next+4 > len(b) || (be.Uint32(b[next:])^h)&0xfffe0c00 != 0 || be.Uint32(b[next:])>>12&15 == 15) {
				start++
				b = b[1:]
				continue
			}
			r.Channels = 2
			if mono {
				r.Channels = 1
			}
			r.Kbps = speed
			r.Rate = rate
			r.Millis = (end - start) * 8 / int64(speed)
			x := side + 4
			if len(b) >= x+12 && (string(b[x:x+4]) == "Xing" || string(b[x:x+4]) == "Info") && be.Uint32(b[x+4:])&1 != 0 {
				r.Millis = int64(be.Uint32(b[x+8:])) * int64(samples) * 1000 / int64(rate)
				r.Kbps = 0
			} else if len(b) >= 54 && string(b[36:40]) == "VBRI" {
				r.Millis = int64(be.Uint32(b[50:])) * int64(samples) * 1000 / int64(rate)
				r.Kbps = 0
			}
			return nil
		}
		// MPA/MPGA also carry Layer I and II. Searching inside a valid
		// Layer II frame can mistake compressed data for a Layer III header.
		if r.Format != "MP3" {
			return errLayout
		}
		if h&0xffe00000 == 0xffe00000 && ver != 1 && layer == 1 && br == 0 && sr < 3 {
			// Let the generic decoder handle free-format frames.
			completeWindow = false
		}
		start++
		b = b[1:]
	}
	if completeWindow {
		return ErrInvalidAudio
	}
	return errLayout
}

func flacBlocks(f io.ReaderAt, r *Record, full, artOnly bool) error {
	return flacBlockData(f, r, full, artOnly, false)
}
func flacBlockData(f io.ReaderAt, r *Record, full, artOnly, textOnly bool) error {
	var pic pictureFrame
	w := borrowWindow(f)
	defer w.release()
	h, e := w.view(0, 4)
	if e != nil || string(h) != "fLaC" {
		return errLayout
	}
	pos := int64(4)
	var artIndex int
	for i := 0; i < 10000; i++ {
		hdr, e := w.view(pos, 4)
		if e != nil {
			return e
		}
		kind := hdr[0] & 127
		last := hdr[0]&128 != 0
		size := int64(be.Uint32(hdr) & 0xffffff)
		pos += 4
		if pos+size > r.Size {
			return errLayout
		}
		switch kind {
		case 0:
			if size != 34 {
				return errLayout
			}
			b, e := w.view(pos, 34)
			if e != nil {
				return e
			}
			x := be.Uint64(b[10:])
			r.Rate = int(x >> 44)
			r.Channels = int(x>>41)&7 + 1
			r.Bits = int(x>>36)&31 + 1
			if r.Rate == 0 {
				return errLayout
			}
			r.Millis = int64(x&0xfffffffff) * 1000 / int64(r.Rate)
		case 4:
			if artOnly || (!full && size > 8192) {
				if err := scanComments(w, pos, size, r, artOnly); err != nil {
					return err
				}
				break
			}
			b, e := w.view(pos, size)
			if e != nil {
				return e
			}
			if e = comments(b, r, full); e != nil {
				return e
			}
		case 6:
			if !textOnly && (artOnly || full) && !pic.front {
				if size < 4 {
					return errLayout
				}
				typ, e := w.view(pos, 4)
				if e != nil {
					return e
				}
				front := be.Uint32(typ) == 3
				if !r.HasCover || front {
					pic.choose(pos, size, front)
					r.CoverIndex = artIndex
				}
			}
			artIndex++
			r.HasCover = true
		}
		pos += size
		if last {
			if i == 0 && kind != 0 || r.Rate == 0 {
				return errLayout
			}
			if pic.size > 0 {
				b, err := readAt(w, pic.pos, pic.size)
				if err != nil {
					return err
				}
				r.Cover = flacArt(b)
			}
			return nil
		}
	}
	return errLayout
}
func flacArt(b []byte) []byte {
	if len(b) < 32 {
		return nil
	}
	i := 8 + int(be.Uint32(b[4:]))
	if i+4 > len(b) {
		return nil
	}
	i += 4 + int(be.Uint32(b[i:])) + 16
	if i+4 > len(b) {
		return nil
	}
	n := int(be.Uint32(b[i:]))
	if i+4+n > len(b) || n > MaxCover {
		return nil
	}
	return b[i+4 : i+4+n]
}
func comments(b []byte, r *Record, full bool) error {
	if len(b) < 8 {
		return errLayout
	}
	i := 4 + int(le.Uint32(b))
	if i+4 > len(b) {
		return errLayout
	}
	count := int(le.Uint32(b[i:]))
	i += 4
	for j := 0; j < count; j++ {
		if i+4 > len(b) {
			return errLayout
		}
		n := int(le.Uint32(b[i:]))
		i += 4
		if i+n > len(b) {
			return errLayout
		}
		key, val, ok := bytes.Cut(b[i:i+n], []byte("="))
		i += n
		if !ok || len(key) > 256 {
			continue
		}
		k := strings.ToUpper(string(key))
		if k == "METADATA_BLOCK_PICTURE" || k == "COVERART" {
			r.HasCover = true
			if full && r.Cover == nil {
				data, e := base64.StdEncoding.AppendDecode(nil, val)
				if e == nil {
					if k == "COVERART" {
						r.Cover = data
					} else {
						r.Cover = flacArt(data)
					}
				}
			}
			continue
		}
		if IsOriginal(k) && len(val) > 0 {
			r.HasLyrics = true
		}
		if !full && (k != "TITLE" && k != "ARTIST" && k != "ALBUM") {
			continue
		}
		if len(val) > 0 {
			text, err := commentText(val)
			if err != nil {
				return err
			}
			if key := commentName(k); key == "TRACKTOTAL" || key == "DISCTOTAL" || key == "ALBUMARTIST" {
				r.Tags.addDistinct(key, text)
			} else {
				r.Tags[k] = append(r.Tags[k], text)
			}
		}
	}
	if full {
		r.Tags.unpackNumbers()
		r.performers = r.Tags["PERFORMER"]
		r.Tags.unpackPerformers()
	}
	return nil
}
