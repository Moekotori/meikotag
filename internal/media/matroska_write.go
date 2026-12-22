package media

import (
	"cmp"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
)

func (m *mkIndex) fileData(f *os.File, p Patch) ([]byte, error) {
	if m.web {
		return nil, errors.New("WebM 仅支持写入文本标签，请取消封面改动")
	}
	var files []ebItem
	var err error
	if e := m.slots[mkFiles]; e.id != 0 {
		files, err = ebReadItems(f, e, maxBlock)
		if err != nil {
			return nil, err
		}
	}
	var out []byte
	index := 0
	for _, file := range files {
		if file.id == 0xbf {
			continue
		}
		if file.id != 0x61a7 {
			out = append(out, file.raw...)
			continue
		}
		index++
		if index-1 != m.cover {
			out = append(out, file.raw...)
			continue
		}
		if len(p.Cover) == 0 {
			continue
		}
		items, e := ebItems(file.data)
		if e != nil {
			return nil, e
		}
		out, err = mkAppendCover(out, items, p.Cover)
		if err != nil {
			return nil, err
		}
	}
	if m.cover < 0 && len(p.Cover) > 0 {
		out, err = mkAppendCover(out, nil, p.Cover)
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return ebCRC(files, out), nil
}

func mkAppendCover(out []byte, items []ebItem, cover []byte) ([]byte, error) {
	mime, err := CheckCover(cover)
	if err != nil {
		return nil, err
	}
	ext := strings.TrimPrefix(mime, "image/")
	if ext == "jpeg" {
		ext = "jpg"
	}
	var data []byte
	for _, item := range items {
		switch item.id {
		case 0xbf, 0x466e, 0x4660, 0x465c:
		default:
			data = append(data, item.raw...)
		}
	}
	if ebValue(items, 0x46ae) == nil {
		var uid [8]byte
		if _, err = rand.Read(uid[:]); err != nil {
			return nil, err
		}
		uid[7] |= 1
		data = append(data, ebEncode(0x46ae, uid[:])...)
	}
	data = append(data, ebEncode(0x466e, []byte("cover."+ext))...)
	data = append(data, ebEncode(0x4660, []byte(mime))...)
	data = append(data, ebEncode(0x465c, cover)...)
	return append(out, ebEncode(0x61a7, ebCRC(items, data))...), nil
}

// Metadata that outgrows its slot is moved to the tail. Replace its original
// space with a Void of exactly the same size, keeping Clusters and Cues at
// their original byte positions. SeekHead targets are relative to Segment.
func mkChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	r := Record{Summary: Summary{Stamp: old.Stamp}, Tags: Tags{}}
	m, err := inspectMK(f, &r, false)
	if err != nil {
		return nil, err
	}
	if m.protected {
		return nil, errors.New("此文件含整个 Segment 的校验，无法局部改写")
	}
	var parts []splice
	edits := map[uint32][]byte{}
	if _, edit := p.Tags["TITLE"]; edit && ebValue(m.info, mkTitle) != nil {
		// A Segment title shadows the TITLE tag in many readers. Replace
		// only this child, storing the new value as a normal global tag.
		var body []byte
		for _, v := range m.info {
			switch v.id {
			case 0xbf:
			case mkTitle:
				body = append(body, ebVoid(int64(len(v.raw)))...)
			default:
				body = append(body, v.raw...)
			}
		}
		slot := m.slots[mkInfo]
		b, ok := ebFit(mkInfo, ebCRC(m.info, body), slot.end-slot.start)
		if !ok {
			return nil, errLayout
		}
		parts = append(parts, splice{slot.start, slot.end, b})
	}
	if len(p.Tags) > 0 {
		tags, e := m.tagData(p.Tags)
		if e != nil {
			return nil, e
		}
		edits[mkTags] = tags
	}
	if p.ChangeCover {
		files, e := m.fileData(f, p)
		if e != nil {
			return nil, e
		}
		edits[mkFiles] = files
	}
	updated, e := m.layoutEdits(f, edits)
	if e != nil {
		return nil, e
	}
	parts = append(parts, updated...)
	slices.SortFunc(parts, func(a, b splice) int { return cmp.Compare(a.start, b.start) })
	return parts, nil
}

// Only the final run of tags and attachments may move freely. Resizing
// these slots instead of leaving a fresh Void on every keystroke keeps
// repeated saves bounded and preserves every audio and cue offset.
func (m *mkIndex) layoutEdits(f io.ReaderAt, edits map[uint32][]byte) ([]splice, error) {
	var parts []splice
	moved := map[uint32]int64{}
	seg := m.segment
	var delta int64
	for _, slot := range m.trailing {
		id := slot.id
		if delta != 0 {
			moved[id] = slot.start - seg.body + delta
		}
		body, ok := edits[id]
		if !ok {
			continue
		}
		delete(edits, id)
		if len(body) > maxBlock-12 {
			return nil, errLayout
		}
		var data []byte
		if body != nil {
			data = ebEncode(id, body)
		} else {
			moved[id] = -1
		}
		parts = append(parts, splice{slot.start, slot.end, data})
		delta += int64(len(data)) - (slot.end - slot.start)
	}
	var tail []byte
	for _, id := range []uint32{mkTags, mkFiles} {
		data, ok := edits[id]
		if !ok {
			continue
		}
		s := m.slots[id]
		if len(data) > maxBlock-12 || s.end-s.start > maxBlock {
			return nil, errLayout
		}
		if s.id == 0 && data == nil {
			continue
		}
		if s.id != 0 && data != nil {
			if fitted, ok := ebFit(id, data, s.end-s.start); ok {
				parts = append(parts, splice{s.start, s.end, fitted})
				continue
			}
			// A previous in-place shrink may have left adjacent padding.
			if next, e := ebAt(f, s.end, seg.end); e == nil && next.id == 0xec && !next.unknown {
				if fitted, ok := ebFit(id, data, next.end-s.start); ok {
					parts = append(parts, splice{s.start, next.end, fitted})
					continue
				}
			}
		}
		if s.id != 0 {
			void := ebVoid(s.end - s.start)
			if void == nil {
				return nil, errLayout
			}
			parts = append(parts, splice{s.start, s.end, void})
		}
		moved[id] = -1
		if data != nil {
			moved[id] = seg.end - seg.body + delta + int64(len(tail))
			tail = append(tail, ebEncode(id, data)...)
		}
	}
	if len(moved) > 0 && m.slots[mkSeek].id != 0 {
		update, err := m.seekUpdate(f, moved)
		if err != nil {
			return nil, err
		}
		parts = append(parts, update)
	}
	if len(tail) > 0 {
		parts = append(parts, splice{seg.end, seg.end, tail})
	}
	delta += int64(len(tail))
	if delta != 0 && !seg.unknown {
		width := int(seg.body-seg.start) - 4
		size := ebSize(seg.end-seg.body+delta, width)
		if len(size) != width {
			return nil, errors.New("Segment 长度字段没有足够空间，已保留原文件")
		}
		parts = append(parts, splice{seg.start + 4, seg.body, size})
	}
	return parts, nil
}

func (m *mkIndex) seekUpdate(f io.ReaderAt, moved map[uint32]int64) (splice, error) {
	s := m.slots[mkSeek]
	items, err := ebReadItems(f, s, MaxText)
	if err != nil {
		return splice{}, err
	}
	var out []byte
	for _, seek := range items {
		if seek.id == 0xbf {
			continue
		}
		if seek.id == 0x4dbb {
			entry, e := ebItems(seek.data)
			if e != nil {
				return splice{}, e
			}
			id := uint32(ebNum(ebValue(entry, 0x53ab)))
			if _, ok := moved[id]; ok {
				if off := ebNum(ebValue(entry, 0x53ac)); int64(off) != m.slots[id].start-m.segment.body {
					return splice{}, errLayout
				}
				continue
			}
		}
		out = append(out, seek.raw...)
	}
	for _, id := range []uint32{mkTags, mkFiles} {
		if pos, ok := moved[id]; ok && pos >= 0 {
			v := ebEncode(0x53ab, ebUint(uint64(id)))
			v = append(v, ebEncode(0x53ac, ebUint(uint64(pos)))...)
			out = append(out, ebEncode(0x4dbb, v)...)
		}
	}
	out = ebCRC(items, out)
	for {
		if data, ok := ebFit(mkSeek, out, s.end-s.start); ok {
			return splice{s.start, s.end, data}, nil
		}
		next, e := ebAt(f, s.end, m.segment.end)
		if e != nil || next.id != 0xec || next.unknown || next.end-s.start > MaxText {
			return splice{}, errors.New("Matroska 索引预留空间不足，已保留原文件")
		}
		s.end = next.end
	}
}
