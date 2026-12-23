package media

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// TAK stores stream properties at the head and APEv2 at the tail. Metadata
// offsets use little-endian numbers, including the packed 35-bit sample count.
func readTAK(f *os.File, r *Record, full bool) error {
	w := borrowWindow(f)
	defer w.release()
	h, err := readAt(w, 0, 10)
	if err != nil {
		return err
	}
	start := int64(0)
	if string(h[:3]) == "ID3" {
		n := syncSize(h[6:])
		if n < 0 {
			return errLayout
		}
		start = n + 10
		h, err = readAt(w, start, 4)
		if err != nil {
			return err
		}
	}
	if string(h[:4]) != "tBaK" {
		return errLayout
	}
	off := start + 4
	for range 256 {
		chunk, e := readAt(w, off, 4)
		if e != nil {
			return e
		}
		size := int64(le.Uint32(chunk) >> 8)
		off += 4
		if off+size > r.Size || chunk[0]&127 == 0 {
			return errLayout
		}
		if chunk[0]&127 == 1 {
			if size < 11 {
				return errLayout
			}
			b, e := readAt(w, off, 11)
			if e != nil {
				return e
			}
			samples := (le.Uint64(b) >> 14) & ((1 << 35) - 1)
			format := le.Uint32(b[6:]) >> 4
			r.Rate = 6000 + int(format&0x3ffff)
			r.Bits = 8 + int((format>>18)&31)
			r.Channels = 1 + int((le.Uint16(b[9:])>>3)&15)
			r.Millis = int64(samples) * 1000 / int64(r.Rate)
			r.Codec = "TAK"
			break
		}
		off += size
	}
	if r.Rate == 0 {
		return errLayout
	}
	return readAPE(f, r, full)
}

func readAPE(f *os.File, r *Record, full bool) error {
	a, e := parseAPE(f, r.Size)
	if e != nil {
		return e
	}
	for _, v := range a.items {
		if v.key == "$ART" {
			r.HasCover = true
			if full {
				_, img, ok := bytes.Cut(v.data, []byte{0})
				if ok && len(img) <= MaxCover {
					r.Cover = img
				}
			}
			continue
		}
		if v.flags&6 != 0 {
			continue
		}
		if IsOriginal(v.key) && len(v.data) > 0 {
			r.HasLyrics = true
		}
		if !full && v.key != "TITLE" && v.key != "ARTIST" && v.key != "ALBUM" {
			continue
		}
		for _, text := range bytes.Split(v.data, []byte{0}) {
			if len(text) > 0 {
				value, err := commentText(text)
				if err != nil {
					return err
				}
				r.Tags[v.key] = append(r.Tags[v.key], value)
			}
		}
	}
	return nil
}

type apeItem struct {
	key       string
	flags     uint32
	raw, data []byte
}
type apeTail struct {
	start, end int64
	items      []apeItem
}

var apeKeys = map[string]string{"TRACK": "TRACKNUMBER", "DISC": "DISCNUMBER", "YEAR": "DATE", "ALBUM ARTIST": "ALBUMARTIST", "ALBUMARTIST": "ALBUMARTIST", "PUBLISHER": "LABEL"}

func parseAPE(f *os.File, size int64) (apeTail, error) {
	end := size
	var a apeTail
	if size >= 128 {
		id, e := readAt(f, end-128, 3)
		if e != nil {
			return a, e
		}
		if string(id) == "TAG" {
			end -= 128
		}
	}
	a.start, a.end = end, end
	if end < 32 {
		return a, nil
	}
	footer, e := readAt(f, end-32, 32)
	if e != nil {
		return a, e
	}
	if string(footer[:8]) != "APETAGEX" {
		return a, nil
	}
	length, count, flags := int64(le.Uint32(footer[12:])), le.Uint32(footer[16:]), le.Uint32(footer[20:])
	if le.Uint32(footer[8:]) != 2000 || length < 32 || length > end-4 || length > maxBlock || count > 65536 || flags&0x60000000 != 0 {
		return a, errLayout
	}
	a.start = end - length
	body, e := readAt(f, a.start, length-32)
	if e != nil {
		return a, e
	}
	if flags&0x80000000 != 0 {
		a.start -= 32
		head, e := readAt(f, a.start, 32)
		if e != nil || !bytes.Equal(head[:20], footer[:20]) || le.Uint32(head[20:])&0x20000000 == 0 {
			return a, errLayout
		}
	}
	for range count {
		if len(body) < 10 {
			return a, errLayout
		}
		n, flags := int(le.Uint32(body)), le.Uint32(body[4:])
		at := bytes.IndexByte(body[8:], 0)
		if at < 1 || at > 255 || at+9+n > len(body) {
			return a, errLayout
		}
		key := strings.ToUpper(string(body[8 : 8+at]))
		if alias := apeKeys[key]; alias != "" {
			key = alias
		}
		if key == "COVER ART (FRONT)" && flags&6 == 2 {
			key = "$ART"
		}
		raw := body[:9+at+n]
		a.items = append(a.items, apeItem{key, flags, raw, raw[9+at:]})
		body = body[len(raw):]
	}
	if len(body) != 0 {
		return a, errLayout
	}
	return a, nil
}
func apeChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	a, err := parseAPE(f, old.Size)
	if err != nil {
		return nil, err
	}
	var payload []byte
	count := uint32(0)
	for _, v := range a.items {
		_, change := p.Tags[v.key]
		if change || v.key == "$ART" && p.ChangeCover {
			if v.flags&1 != 0 || v.flags&6 != 0 && v.key != "$ART" {
				return nil, errors.New("无法覆盖只读或二进制 APE 标签")
			}
			continue
		}
		payload = append(payload, v.raw...)
		count++
	}
	add := func(k string, b []byte, flag uint32) {
		payload = le.AppendUint32(payload, uint32(len(b)))
		payload = le.AppendUint32(payload, flag)
		payload = append(payload, k...)
		payload = append(payload, 0)
		payload = append(payload, b...)
		count++
	}
	for _, k := range slices.Sorted(maps.Keys(p.Tags)) {
		vals := p.Tags[k]
		if len(vals) == 0 {
			continue
		}
		switch k {
		case "DATE":
			k = "Year"
		case "TRACKNUMBER":
			k = "Track"
		case "DISCNUMBER":
			k = "Disc"
		case "ALBUMARTIST":
			k = "Album Artist"
		}
		if len(k) < 2 || len(k) > 255 || strings.ContainsAny(k, "\x00=") || strings.IndexFunc(k, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
			return nil, errors.New("APE 标签名需使用 2 到 255 个可打印的英文字符")
		}
		add(k, []byte(strings.Join(vals, "\x00")), 0)
	}
	if p.ChangeCover && len(p.Cover) > 0 {
		mime, e := CheckCover(p.Cover)
		if e != nil {
			return nil, e
		}
		name := filepath.Base("cover." + strings.TrimPrefix(mime, "image/"))
		add("Cover Art (Front)", append([]byte(name+"\x00"), p.Cover...), 2)
	}
	if len(payload) > maxBlock-32 {
		return nil, errLayout
	}
	block := func(flags uint32) []byte {
		b := le.AppendUint32([]byte("APETAGEX"), 2000)
		b = le.AppendUint32(b, uint32(len(payload)+32))
		b = le.AppendUint32(b, count)
		b = le.AppendUint32(b, flags)
		return le.AppendUint64(b, 0)
	}
	data := append(block(0xa0000000), payload...)
	data = append(data, block(0x80000000)...)
	return []splice{{a.start, a.end, data}}, nil
}
