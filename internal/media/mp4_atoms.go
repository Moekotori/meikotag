package media

import (
	"errors"
	"os"
	"strings"
	"unicode/utf8"
)

// Only descend into the iTunes metadata path. In particular, skip mdat
// and large image data by offset, even if the movie precedes the audio.
type mp4Box struct {
	kind          string
	at, data, end int64
}

func mp4Header(h []byte, at, end int64) (mp4Box, error) {
	var b mp4Box
	if at < 0 || end-at < 8 || len(h) < 8 {
		return b, errLayout
	}
	size := int64(be.Uint32(h[:4]))
	b = mp4Box{kind: string(h[4:8]), at: at, data: at + 8}
	switch size {
	case 0:
		size = end - at
	case 1:
		if end-at < 16 || len(h) < 16 {
			return b, errLayout
		}
		size = int64(be.Uint64(h[8:16]))
		b.data += 8
	}
	if size < b.data-at || size > end-at {
		return b, errLayout
	}
	b.end = at + size
	return b, nil
}

type appleItem struct {
	owner, name string
	raw         []byte
	values      []string
	opaque      bool
}

func (x appleItem) key() string {
	if x.owner != "com.apple.iTunes" || x.name == "" {
		return ""
	}
	return mp4Key(strings.ToUpper(x.name))
}
func appleField(b []byte) (appleItem, error) {
	x := appleItem{raw: b}
	parent, err := mp4Header(b, 0, int64(len(b)))
	if err != nil {
		return x, err
	}
	for pos := parent.data; pos < parent.end; {
		child, e := mp4Header(b[pos:], pos, parent.end)
		if e != nil {
			return x, e
		}
		raw := b[child.data:child.end]
		if len(raw) < 4 {
			return x, errLayout
		}
		switch child.kind {
		case "mean", "name":
			if len(raw) > 4096 || !utf8.Valid(raw[4:]) {
				x.opaque = true
			}
			if child.kind == "mean" {
				if x.owner != "" {
					x.opaque = true
				}
				x.owner = string(raw[4:])
			} else {
				if x.name != "" {
					x.opaque = true
				}
				x.name = string(raw[4:])
			}
		case "data":
			if len(raw) < 8 || be.Uint32(raw) != 1 || !utf8.Valid(raw[8:]) || len(x.values) > 8192 {
				x.opaque = true
			} else {
				x.values = append(x.values, string(raw[8:]))
			}
		default:
			x.opaque = true
		}
		pos = child.end
	}
	return x, nil
}

// Batch small item tables instead of seeking for each eight-byte header.
// Larger tables (including large cover art) still use bounded random reads.
const smallAppleList = 32 << 10

type mp4Index struct {
	small  []byte
	list   mp4Box
	limit  int64 // end of an immediately following free box, if present
	items  []mp4Box
	custom []appleItem
}

func inspectMP4(f *os.File) (mp4Index, error) {
	var m mp4Index
	info, e := f.Stat()
	if e != nil {
		return m, e
	}
	remaining, boxes := int64(2*MaxText), 32768
	var h [16]byte
	header := func(level int, pos, end int64) (mp4Box, error) {
		if level == 4 && m.small != nil {
			return mp4Header(m.small[pos-m.list.data:], pos, end)
		}
		if end-pos < 8 {
			return mp4Box{}, errLayout
		}
		if _, err := f.ReadAt(h[:8], pos); err != nil {
			return mp4Box{}, err
		}
		if be.Uint32(h[:4]) == 1 && end-pos >= 16 {
			if _, err := f.ReadAt(h[8:], pos+8); err != nil {
				return mp4Box{}, err
			}
		}
		return mp4Header(h[:], pos, end)
	}
	var scan func(int, int64, int64) error
	scan = func(level int, pos, end int64) error {
		for pos < end {
			if boxes <= 0 {
				return errors.New("MP4 元数据项过多，无法安全核对")
			}
			boxes--
			box, err := header(level, pos, end)
			if err != nil {
				return err
			}
			pos = box.end
			if level == 4 {
				m.items = append(m.items, box)
				if box.kind == "----" {
					remaining -= box.end - box.at
					if remaining < 0 {
						return errors.New("MP4 自定义字段过大，已停止改写")
					}
					var raw []byte
					if m.small != nil {
						raw = m.small[box.at-m.list.data : box.end-m.list.data]
					} else {
						var e error
						raw, e = readAt(f, box.at, box.end-box.at)
						if e != nil {
							return e
						}
					}
					x, e := appleField(raw)
					if e != nil {
						return e
					}
					m.custom = append(m.custom, x)
				}
				continue
			}
			if level == 3 && box.kind == "free" && m.list.end == box.at {
				m.limit = box.end
			}
			if box.kind != ([4]string{"moov", "udta", "meta", "ilst"})[level] {
				continue
			}
			start := box.data
			if level == 2 {
				start += 4
			}
			if level == 3 {
				if m.list.end != 0 || box.data != box.at+8 || box.end-box.at > maxBlock*4 {
					return errors.New("不支持改写此 MP4 元数据布局")
				}
				m.list = box
				m.limit = box.end
				if n := box.end - box.data; n > 0 && n <= smallAppleList {
					m.small, err = readAt(f, box.data, n)
					if err != nil {
						return err
					}
				}
			}
			if err := scan(level+1, start, box.end); err != nil {
				return err
			}
		}
		return nil
	}
	e = scan(0, 0, info.Size())
	return m, e
}

func appleBox(kind string, data []byte) []byte {
	out := be.AppendUint32(make([]byte, 0, len(data)+8), uint32(len(data)+8))
	out = append(out, kind...)
	return append(out, data...)
}
func appleText(name string, vs []string) []byte {
	buf := appleBox("mean", []byte("\x00\x00\x00\x00com.apple.iTunes"))
	buf = append(buf, appleBox("name", append(make([]byte, 4), name...))...)
	for _, v := range vs {
		data := make([]byte, 8, len(v)+8)
		data[3] = 1
		buf = append(buf, appleBox("data", append(data, v...))...)
	}
	return appleBox("----", buf)
}
