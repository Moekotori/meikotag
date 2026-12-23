package media

import (
	"bytes"
	"cmp"
	"math"
	"os"
	"slices"
	"strings"
)

// OpenMG uses the ID3v2.3 frame layout with a different 3-byte signature.
// Normalize a private metadata buffer only, never the EA3 audio header.
func omaTag(f *os.File, r *Record, n int64) (idTag, error) {
	b, e := readAt(f, 0, n)
	if e != nil || len(b) < 10 {
		return idTag{}, errLayout
	}
	copy(b, "ID3")
	return parseID3(b, r, r.fullRead)
}
func omaChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 10)
	if e != nil {
		return nil, e
	}
	var end int64
	magic := "ea3"
	t := idTag{version: 3}
	if string(h[:3]) != "EA3" {
		magic = string(h[:3])
		end = 10 + syncSize(h[6:])
		if (magic != "ID3" && magic != "ea3") || h[5] != 0 || h[3] < 3 || h[3] > 4 || end > maxBlock {
			return nil, errCompanion
		}
		t, e = omaTag(f, &Record{Tags: Tags{}, fullRead: true}, end)
		if e != nil {
			return nil, e
		}
		if t.unsafe {
			return nil, errCompanion
		}
	}
	data, e := t.apply(p)
	if e != nil {
		return nil, e
	}
	copy(data[0], magic)
	parts := make([]splice, len(data))
	for i, b := range data {
		parts[i].data = b
	}
	parts[len(parts)-1].end = end
	return parts, nil
}

func (l *layout) portableMetadata(id string, at, n int64, infos Tags) error {
	start, end := at-8, min(l.appendAt, at+n+(n&1))
	if id == "LIST" || id == "list" {
		if n < 4 {
			return nil
		}
		h, e := readAt(l.src, at, 4)
		if e != nil || string(h) != "INFO" {
			return e
		}
		if n > MaxText {
			if l.preparing {
				return errCompanion
			}
			return nil
		}
		b, e := readAt(l.src, at, n)
		if e != nil {
			return e
		}
		if l.preparing {
			l.info = append(l.info, splice{start, end, b})
		} else {
			_, e = l.patchInfo(b, infos, nil)
		}
		return e
	}
	return l.id3(at, n, start, end)
}

var portableKeys = []string{"INAM", "IART", "IPRD", "ICRD", "IGNR", "ITRK", "ICMT", "ICOP", "IWRI", "IMUS", "IENG", "ILNG", "IPUB", "ISBJ"}

// INFO keeps text visible in RIFF readers. WAVE variants additionally
// carry ID3 for lyrics, artwork, repeated values and fields without INFO IDs.
// Packet tables, fmt extensions, fact and data chunks are never regenerated.
func portableChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 12)
	if e != nil {
		return nil, e
	}
	end := 8 + int64(le.Uint32(h[4:]))
	if end != old.Size {
		return nil, errCompanion
	}
	wave := string(h[8:]) == "WAVE"
	r := Record{Summary: old.Summary, Tags: Tags{}, fullRead: true}
	l := layout{src: f, r: &r, kind: "RIFF", order: le, full: true, preparing: true, appendAt: end}
	for pos := int64(12); pos < end; {
		h, e := readAt(f, pos, 8)
		if e != nil {
			return nil, e
		}
		n := int64(le.Uint32(h[4:]))
		if pos+8+n > end {
			return nil, errLayout
		}
		switch id := string(h[:4]); id {
		case "LIST", "list", "ID3 ", "ID32", "id3 ":
			if e = l.portableMetadata(id, pos+8, n, nil); e != nil {
				return nil, e
			}
		}
		pos += 8 + n + (n & 1)
	}
	parts, e := l.portableSplices(p, wave)
	if e != nil {
		return nil, e
	}
	return sizedParts(parts, 4, end-8, le)
}

func (l *layout) portableSplices(p Patch, wave bool) ([]splice, error) {
	end := l.appendAt
	if l.tag.unsafe || !wave && l.idEnd != 0 {
		return nil, errCompanion
	}
	var parts []splice
	if end&1 != 0 {
		// Final data chunks may omit their alignment byte.
		if l.idEnd == end || len(l.info) > 0 && l.info[len(l.info)-1].end == end {
			return nil, errCompanion
		}
		parts = append(parts, splice{end, end, []byte{0}})
	}
	// Remove changed fields and aliases everywhere, then add a single
	// canonical copy to the first INFO list. Keep unknown subchunks verbatim.
	remove := Tags{}
	for k := range p.Tags {
		remove[k] = nil
	}
	extra := []byte("INFO")
	for _, id := range portableKeys {
		values := p.Tags[infoKeys[id]]
		if len(values) > 0 {
			extra = append(extra, l.chunk(id, append([]byte(strings.Join(values, " / ")), 0))...)
		}
	}
	for _, chunk := range l.info {
		b, e := l.patchInfo(chunk.data, nil, remove)
		if e != nil {
			return nil, e
		}
		b = append(b, extra[4:]...)
		extra = extra[:4]
		if !bytes.Equal(b, chunk.data) {
			if len(b) > MaxText {
				return nil, errCompanion
			}
			parts = append(parts, splice{chunk.start, chunk.end, l.chunk("LIST", b)})
		}
	}
	if len(extra) > 4 {
		if len(extra) > MaxText {
			return nil, errCompanion
		}
		parts = append(parts, splice{end, end, l.chunk("LIST", extra)})
	}
	if wave {
		tag, e := l.tag.apply(p)
		if e != nil {
			return nil, e
		}
		if l.idEnd == 0 {
			l.idStart, l.idEnd = end, end
		}
		parts = l.spliceID3(parts, "id3 ", tag)
	}
	return parts, nil
}

func sizedParts(parts []splice, at, size int64, order byteOrder) ([]splice, error) {
	for _, s := range parts {
		size += int64(len(s.data)) - (s.end - s.start)
	}
	if size < 0 || size >= math.MaxUint32 {
		return nil, errCompanion
	}
	parts = append(parts, splice{at, at + 4, order.AppendUint32(nil, uint32(size))})
	slices.SortStableFunc(parts, func(a, b splice) int { return cmp.Compare(a.start, b.start) })
	return parts, nil
}
