package media

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
)

// A native FLAC edit only touches the corresponding Vorbis entries and the
// selected picture. Streaminfo, CUE sheets, vendor padding and unknown metadata
// survive untouched. The Ogg mapping uses the same block encoding.
func flacBlock(kind byte, payload []byte) ([]byte, error) {
	if len(payload) > 0xffffff {
		return nil, errors.New("单个 FLAC 元数据块需要小于 16 MiB")
	}
	b := be.AppendUint32(nil, uint32(kind)<<24|uint32(len(payload)))
	return append(b, payload...), nil
}
func newPicture(data []byte) ([]byte, error) {
	b, err := (Picture{Kind: 3, Data: data}).flacBlock()
	if err != nil {
		return nil, err
	}
	return b[4:], nil
}

// Only the headers are needed to retain a picture's role and description.
// Refuse an incomplete header rather than silently discarding its credits.
func adjustedPicture(header []byte, size int64, data []byte) ([]byte, error) {
	if len(header) < 12 || be.Uint32(header) > 20 {
		return nil, errGallery
	}
	i := 8 + int(be.Uint32(header[4:]))
	if i+4 > len(header) || string(header[8:i]) == "-->" {
		return nil, errGallery
	}
	end := i + 4 + int(be.Uint32(header[i:]))
	if end+20 > len(header) || int64(end+20)+int64(be.Uint32(header[end+16:])) != size {
		return nil, errGallery
	}
	return (Picture{Kind: byte(be.Uint32(header)), Description: string(header[i+4 : end]), Data: data}).flacBlock()
}
func editComment(b []byte, p Patch) ([]byte, error) {
	if b == nil {
		b = le.AppendUint32(nil, 8)
		b = append(b, "MeikoTag"...)
		b = le.AppendUint32(b, 0)
	}
	if len(b) < 8 {
		return nil, errLayout
	}
	off := 4 + int(le.Uint32(b))
	if off+4 > len(b) {
		return nil, errLayout
	}
	count := le.Uint32(b[off:])
	n := uint32(0)
	out := slices.Clone(b[:off+4])
	pos := off + 4
	for range count {
		if pos+4 > len(b) {
			return nil, errLayout
		}
		size := int(le.Uint32(b[pos:]))
		end := pos + 4 + size
		if end > len(b) {
			return nil, errLayout
		}
		k, _, ok := bytes.Cut(b[pos+4:end], []byte{'='})
		key := strings.ToUpper(string(k))
		_, edited := p.Tags[key]
		if p.ChangeCover && (key == "METADATA_BLOCK_PICTURE" || key == "COVERART" || key == "COVERARTMIME") {
			// These may contain multiple images. A replacement of one embedded
			// picture must not also erase the others.
			return nil, errors.New("包含旧式注释封面，请保留封面并单独编辑文本")
		}
		if !ok || !edited {
			out = append(out, b[pos:end]...)
			n++
		}
		pos = end
	}
	for _, k := range slices.Sorted(maps.Keys(p.Tags)) {
		if strings.IndexFunc(k, func(r rune) bool { return r < 32 || r > 125 || r == '=' }) >= 0 {
			return nil, errors.New("FLAC 标签名只支持可打印的 ASCII 字符")
		}
		for _, v := range p.Tags[k] {
			out = le.AppendUint32(out, uint32(len(k)+1+len(v)))
			out = append(out, k...)
			out = append(out, '=')
			out = append(out, v...)
			n++
		}
	}
	le.PutUint32(out[off:], n)
	return append(out, b[pos:]...), nil
}

// Items are independent splice ranges; large existing pictures never have to
// be loaded a second time just to write a title.
func flacChanges(src *os.File, old Record, p Patch) ([]splice, error) {
	w := borrowWindow(src)
	defer w.release()
	pos := int64(4)
	var parts []splice
	var seen, artDone bool
	var artIndex int
	var last int64
	var lastKind byte
	var oldFinal int64
	var oldFinalKind byte
	for steps := 0; ; steps++ {
		if steps > 10000 {
			return nil, errLayout
		}
		hdr, e := readAt(w, pos, 4)
		if e != nil {
			return nil, e
		}
		kind := hdr[0] & 127
		size := int64(be.Uint32(hdr) & 0xffffff)
		end := pos + 4 + size
		if end > old.Size || steps == 0 && (kind != 0 || size != 34) {
			return nil, errLayout
		}
		var data, block []byte
		var change bool
		switch kind {
		case 4:
			if seen {
				return nil, errors.New("存在多个 FLAC 注释块，已停止写入")
			}
			seen = true
			if len(p.Tags) > 0 || p.ChangeCover {
				b, e := readAt(w, pos+4, size)
				if e != nil {
					return nil, e
				}
				data, e = editComment(b, p)
				if e != nil {
					return nil, e
				}
				change = !bytes.Equal(b, data)
			}
		case 6:
			if p.Pictures != nil {
				change = true
			} else if p.ChangeCover && artIndex == old.CoverIndex {
				change, artDone = true, true
				if len(p.Cover) > 0 {
					header, e := readAt(w, pos+4, min(size, 8192))
					if e != nil {
						return nil, e
					}
					block, e = adjustedPicture(header, size, p.Cover)
					if e != nil {
						return nil, e
					}
				}
			}
			artIndex++
		}
		if change {
			if data != nil {
				block, e = flacBlock(kind, data)
				if e != nil {
					return nil, e
				}
			}
			parts = append(parts, splice{pos, end, block})
		}
		if !change || block != nil {
			last = pos
			lastKind = kind
		}
		oldFinal, oldFinalKind = pos, kind
		pos = end
		if hdr[0]&128 != 0 {
			break
		}
	}
	if !seen && len(p.Tags) > 0 {
		b, e := editComment(nil, p)
		if e != nil {
			return nil, e
		}
		block, e := flacBlock(4, b)
		if e != nil {
			return nil, e
		}
		parts = append(parts, splice{pos, pos, block})
	}
	if p.Pictures != nil {
		for _, pic := range p.Pictures {
			block, e := pic.flacBlock()
			if e != nil {
				return nil, e
			}
			parts = append(parts, splice{pos, pos, block})
		}
	} else if p.ChangeCover && !artDone && len(p.Cover) > 0 {
		block, e := (Picture{Kind: 3, Data: p.Cover}).flacBlock()
		if e != nil {
			return nil, e
		}
		parts = append(parts, splice{pos, pos, block})
	}
	// Toggle only last-block flags affected by a deletion or append.
	if len(parts) == 0 {
		return nil, nil
	}
	lastEdited := -1
	for i, a := range parts {
		if len(a.data) > 0 && a.start >= last {
			last = a.start
			lastEdited = i
		}
	}
	if lastEdited >= 0 {
		parts[lastEdited].data[0] |= 128
	} else if last != oldFinal {
		parts = append(parts, splice{last, last + 1, []byte{lastKind | 128}})
	}
	// If an extra block was added, the previous final block may be unchanged.
	if last == pos && !slices.ContainsFunc(parts, func(x splice) bool { return x.start == oldFinal }) {
		parts = append(parts, splice{oldFinal, oldFinal + 1, []byte{oldFinalKind}})
	}
	slices.SortStableFunc(parts, func(a, b splice) int { return int(a.start - b.start) })
	return parts, nil
}
