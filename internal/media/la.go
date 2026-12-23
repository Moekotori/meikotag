package media

import (
	"math"
	"os"
)

// LA04 preserves the original WAVE chunks preceding the data header.
// The sample count, compression flags, CRC and absolute seek table follow
// those chunks. The last address points to the original WAVE trailer.
func (l *layout) laHeader(b []byte) (int64, []byte, error) {
	end := l.appendAt
	if end < 40 || end > l.r.Size-13 || end&1 != 0 {
		return 0, nil, errLayout
	}
	infos := Tags{}
	for at, steps := int64(40), 0; at < end; steps++ {
		if steps >= 4096 || end-at < 8 {
			return 0, nil, errLayout
		}
		h, e := headerAt(l.src, b, at, 8)
		if e != nil {
			return 0, nil, e
		}
		n := int64(le.Uint32(h[4:]))
		if n+n%2 > end-at-8 {
			return 0, nil, errLayout
		}
		switch id := string(h[:4]); id {
		case "LIST", "list", "ID3 ", "id3 ", "ID32":
			if e = l.portableMetadata(id, at+8, n, infos); e != nil {
				return 0, nil, e
			}
		case "data", "fmt ":
			return 0, nil, errLayout
		}
		at += 8 + n + n%2
	}
	for k, v := range infos {
		if l.r.Tags.First(k) == "" {
			l.r.Tags[k] = v
		}
	}
	params, e := headerAt(l.src, b, end, 9)
	if e != nil {
		return 0, nil, e
	}
	units := int64(le.Uint32(params))
	points := int64(0)
	if params[4]&1 != 0 {
		points = units / (61440 * 19)
	}
	index, e := headerAt(l.src, b, end+9, (points+1)*4)
	if e != nil {
		return 0, nil, e
	}
	previous := end + 9 + int64(len(index))
	for i := 0; i < len(index); i += 4 {
		offset := int64(le.Uint32(index[i:]))
		if offset <= previous || offset > l.r.Size {
			l.r.noEmbedded = true
			break
		}
		previous = offset
	}
	if previous != l.r.Size || params[4]&^3 != 0 || int64(le.Uint32(b[4:])) != end-4+units*int64(l.r.Bits/8) {
		l.r.noEmbedded = true
	}
	return units, index, nil
}

func laChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	h, e := readAt(f, 0, 40)
	if e != nil {
		return nil, e
	}
	if string(h[:4]) != "LA04" {
		return nil, errCompanion
	}
	end := int64(le.Uint32(h[12:])) + 16
	r := Record{Summary: old.Summary, Tags: Tags{}, fullRead: true}
	l := layout{src: f, r: &r, kind: "RIFF", order: le, full: true, preparing: true, appendAt: end}
	_, index, e := l.laHeader(h)
	if e != nil {
		return nil, e
	}
	if r.noEmbedded {
		return nil, errCompanion
	}
	parts, e := l.portableSplices(p, true)
	if e != nil {
		return nil, e
	}
	var delta int64
	for _, part := range parts {
		delta += int64(len(part.data)) - (part.end - part.start)
	}
	if end+delta > maxBlock || old.Size+delta > math.MaxUint32 {
		return nil, errCompanion
	}
	if delta != 0 {
		for i := 0; i < len(index); i += 4 {
			v := int64(le.Uint32(index[i:])) + delta
			le.PutUint32(index[i:], uint32(v))
		}
		parts = append(parts, splice{12, 16, le.AppendUint32(nil, uint32(end-16+delta))}, splice{end + 9, end + 9 + int64(len(index)), index})
	}
	return sizedParts(parts, 4, int64(le.Uint32(h[4:])), le)
}
