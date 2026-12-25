package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"go.senan.xyz/taglib"
)

// TagLib projects freeform names through a case-insensitive property map.
// Save the original items before writing the temporary file so normalized
// aliases cannot silently duplicate, erase, or change an untouched field.
func snapshotApple(path string, wire Tags) (mp4Index, error) {
	f, e := os.Open(path)
	if e != nil {
		return mp4Index{}, e
	}
	defer f.Close()
	m, e := inspectMP4(f)
	if e != nil {
		return m, e
	}
	for _, v := range m.custom {
		if _, edited := wire[diskName(v.key())]; edited && v.opaque {
			return m, fmt.Errorf("MP4 自定义项 %s 含非文本数据，不能安全改写", v.name)
		}
	}
	return m, nil
}

func desiredApple(old, now mp4Index, wire Tags) ([][]byte, error) {
	var keep [][]byte
	changes := map[string]string{}
	for _, item := range old.custom {
		k := diskName(item.key())
		if _, edited := wire[k]; !edited || k == "" {
			keep = append(keep, item.raw)
		} else if changes[k] == "" {
			changes[k] = item.name
		}
	}
	// New native atoms (trkn, disk, covr etc.) remain entirely under
	// TagLib's control. Only reconstruct actual textual freeform items.
	for _, item := range now.custom {
		k := diskName(item.key())
		if _, edited := wire[k]; !edited || k == "" || changes[k] != "" {
			continue
		}
		if item.opaque && len(wire[k]) != 0 {
			return nil, fmt.Errorf("无法安全写入 MP4 自定义项 %s", item.name)
		}
		changes[k] = item.name
	}
	for _, k := range slices.Sorted(maps.Keys(changes)) {
		if len(wire[k]) == 0 {
			continue
		}
		name := changes[k]
		if standard := id3CustomName(k); standard != k {
			name = standard
		}
		if k == "MUSICBRAINZ_TRACKID" {
			name = "MusicBrainz Track Id"
		}
		keep = append(keep, appleText(name, wire[k]))
	}
	return keep, nil
}

func matchesApple(items []appleItem, want [][]byte) bool {
	if len(items) != len(want) {
		return false
	}
	for i, item := range items {
		if !bytes.Equal(item.raw, want[i]) {
			return false
		}
	}
	return true
}

func reconcileApple(ctx context.Context, path string, old mp4Index, wire Tags, reserve bool) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	m, e := inspectMP4(f)
	if e != nil {
		return e
	}
	want, e := desiredApple(old, m, wire)
	if e != nil {
		return e
	}
	if matchesApple(m.custom, want) {
		return nil
	}
	var size int64 = 8
	for _, b := range m.items {
		if b.kind != "----" {
			size += b.end - b.at
		}
	}
	for _, data := range want {
		size += int64(len(data))
	}
	free := m.limit - m.list.at - size
	if m.list.end == 0 || free < 0 || free > 0 && free < 8 {
		if !reserve || free < -MaxText {
			return errors.New("MP4 自定义项重排空间不足，已保留原件")
		}
		if e = f.Close(); e != nil {
			return e
		}
		// Let TagLib adjust chunk offsets if the metadata really must grow.
		// This temporary item is excluded from the verified final list.
		name := "MEIKOTAG_PADDING"
		for _, l := range [][]appleItem{old.custom, m.custom} {
			for _, item := range l {
				if item.key() == name {
					return errors.New("MP4 已有同名占位字段，已保留原件")
				}
			}
		}
		if _, exists := wire[name]; exists {
			return errors.New("MP4 同名占位字段冲突")
		}
		if e = taglib.WriteTags(path, Tags{name: {strings.Repeat(" ", int(128-free))}}, 0); e != nil {
			return e
		}
		return reconcileApple(ctx, path, old, wire, false)
	}
	if free > 1<<32-1 || size > 1<<32-1 {
		return errLayout
	}
	if e = m.replaceCustom(ctx, f, want, size, free); e != nil {
		return e
	}
	after, e := inspectMP4(f)
	if e != nil {
		return e
	}
	if !matchesApple(after.custom, want) {
		return errors.New("MP4 原始自定义项回读不一致，已停止替换")
	}
	return f.Close()
}

// Compact only towards lower offsets using a bounded copy buffer. The
// combined ilst/free extent and every audio chunk offset stay unchanged.
func (m mp4Index) replaceCustom(ctx context.Context, f *os.File, want [][]byte, size, free int64) error {
	if m.small != nil && size <= smallAppleList {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Combine the rebuilt table, any padding header, and the bytes
		// removed from the old table into one write. Leave other padding alone.
		end := size
		if free > 0 {
			end += 8
		}
		data := make([]byte, 0, max(end, m.list.end-m.list.at))
		data = append(be.AppendUint32(data, uint32(size)), "ilst"...)
		for _, item := range m.items {
			if item.kind != "----" {
				data = append(data, m.small[item.at-m.list.data:item.end-m.list.data]...)
			}
		}
		for _, raw := range want {
			data = append(data, raw...)
		}
		if int64(len(data)) != size || m.list.at+size+free != m.limit {
			return errLayout
		}
		if free > 0 {
			data = append(be.AppendUint32(data, uint32(free)), "free"...)
		}
		_, err := f.WriteAt(data[:cap(data)], m.list.at)
		return err
	}
	block := borrowBlock()
	defer block.release()
	buf := block[:]
	pos := m.list.data
	for _, item := range m.items {
		if item.kind == "----" {
			continue
		}
		for from := item.at; from < item.end; {
			if e := ctx.Err(); e != nil {
				return e
			}
			n := min(int64(len(buf)), item.end-from)
			if from != pos {
				if _, e := f.ReadAt(buf[:n], from); e != nil {
					return e
				}
				if _, e := f.WriteAt(buf[:n], pos); e != nil {
					return e
				}
			}
			from += n
			pos += n
		}
	}
	for _, data := range want {
		if e := ctx.Err(); e != nil {
			return e
		}
		if _, e := f.WriteAt(data, pos); e != nil {
			return e
		}
		pos += int64(len(data))
	}
	if pos != m.list.at+size || pos+free != m.limit {
		return errLayout
	}
	if _, e := f.WriteAt(be.AppendUint32(nil, uint32(size)), m.list.at); e != nil {
		return e
	}
	if free > 0 {
		h := append(be.AppendUint32(nil, uint32(free)), "free"...)
		if _, e := f.WriteAt(h, pos); e != nil {
			return e
		}
		pos += 8
		// Clear discarded metadata without rewriting unrelated old padding.
		if pos < m.list.end {
			clear(buf[:min(int64(len(buf)), m.list.end-pos)])
		}
		for pos < m.list.end {
			if e := ctx.Err(); e != nil {
				return e
			}
			n := min(m.list.end-pos, int64(len(buf)))
			if _, e := f.WriteAt(buf[:n], pos); e != nil {
				return e
			}
			pos += n
		}
	}
	return nil
}
